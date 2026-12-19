package commands

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/tana9/yazipane/internal/testutil"
)

// IFileOperation でのコピー / 移動と、件数の数え方。
// ダイアログを出さないフラグ（FOFSilent など）を付け、一時フォルダの小さなファイルで実際に動かす。

// テストではダイアログ（進捗・確認・エラー）を出さない
const fileOpsQuiet = FOFSilent | FOFNoErrorUI

const (
	fofNoConfirmation = 0x10
	fofxKeepNewerFile = 0x00400000
)

type fileOpsFixture struct {
	t   *testing.T
	src string
	dst string
}

func newFileOpsFixture(t *testing.T) *fileOpsFixture {
	t.Helper()
	tmp := t.TempDir()
	f := &fileOpsFixture{t: t, src: filepath.Join(tmp, "src"), dst: filepath.Join(tmp, "dst")}
	for _, d := range []string{f.src, f.dst} {
		if err := os.MkdirAll(d, 0o777); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *fileOpsFixture) pathOf(rel string) string {
	return filepath.Join(filepath.Dir(f.src), rel)
}

func (f *fileOpsFixture) file(rel, content string) string {
	f.t.Helper()
	path := f.pathOf(rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		f.t.Fatal(err)
	}
	return path
}

// run は IFileOperation が STA のスレッドでしか使えないため、STA で実行する。
func run(t *testing.T, move bool, dest string, paths []string, flags uint32) OpResult {
	t.Helper()
	result, err := testutil.StaRun(func() (OpResult, error) {
		return Execute(move, dest, paths, flags), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestFileOps_コピーしたファイルとフォルダを1件ずつ数える(t *testing.T) {
	f := newFileOpsFixture(t)
	a := f.file(`src/a.txt`, "a")
	f.file(`src/sub/b.txt`, "b")
	f.file(`src/sub/c.txt`, "c")

	result := run(t, false, f.dst, []string{a, f.pathOf(`src/sub`)}, fileOpsQuiet)

	// フォルダの中身（b.txt と c.txt）は数えず、渡した 2 件だけを数える
	want := OpResult{Code: opDone, Succeeded: 2, Skipped: 0, Errors: 0}
	if result != want {
		t.Fatalf("got %+v, want %+v", result, want)
	}
	if result.Counts() != "2 0 0" {
		t.Errorf("Counts() = %q", result.Counts())
	}
	if _, err := os.Stat(f.pathOf(`dst/a.txt`)); err != nil {
		t.Error("dst/a.txt が無い")
	}
	if _, err := os.Stat(f.pathOf(`dst/sub/c.txt`)); err != nil {
		t.Error("dst/sub/c.txt が無い")
	}
	if _, err := os.Stat(a); err != nil {
		t.Error("コピー元は残るはず")
	}
}

func TestFileOps_移動するとコピー元から消える(t *testing.T) {
	f := newFileOpsFixture(t)
	a := f.file("src/a.txt", "a")

	result := run(t, true, f.dst, []string{a}, fileOpsQuiet)

	want := OpResult{Code: opDone, Succeeded: 1}
	if result != want {
		t.Fatalf("got %+v, want %+v", result, want)
	}
	if _, err := os.Stat(f.pathOf("dst/a.txt")); err != nil {
		t.Error("dst/a.txt が無い")
	}
	if _, err := os.Stat(a); err == nil {
		t.Error("コピー元に残っている")
	}
}

func TestFileOps_同じフォルダへのコピーは別の名前で複製する(t *testing.T) {
	f := newFileOpsFixture(t)
	a := f.file("src/a.txt", "a")

	result := run(t, false, f.src, []string{a}, fileOpsQuiet)

	if result.Succeeded != 1 {
		t.Fatalf("Succeeded = %d, want 1", result.Succeeded)
	}
	entries, err := os.ReadDir(f.src)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
}

func TestFileOps_同じフォルダへの移動は対象が無い扱い(t *testing.T) {
	f := newFileOpsFixture(t)
	a := f.file("src/a.txt", "a")

	result := run(t, true, f.src, []string{a}, fileOpsQuiet)
	if result.Code != opNothing {
		t.Fatalf("code = %d, want opNothing", result.Code)
	}
	if result.Skipped != 1 {
		t.Fatalf("skipped = %d, want 1（既に反対側にある件数が消えないこと）", result.Skipped)
	}
}

func TestFileOps_計画を同じフォルダへのコピーと通常の操作に分ける(t *testing.T) {
	f := newFileOpsFixture(t)
	same := f.file("src/same.txt", "same")
	other := f.file("other/other.txt", "other")
	states := map[string]string{same: "pending", other: "pending"}

	plan, err := planFileOperation(false, f.src, []string{same, other}, states)
	if err != nil {
		t.Fatal(err)
	}

	if len(plan.groups) != 2 {
		t.Fatalf("len(plan.groups) = %d, want 2", len(plan.groups))
	}
	if len(plan.groups[0].sources) != 1 || plan.groups[0].sources[0] != other || plan.groups[0].renameOnCollision {
		t.Errorf("通常の操作のグループ = %+v", plan.groups[0])
	}
	if len(plan.groups[1].sources) != 1 || plan.groups[1].sources[0] != same || !plan.groups[1].renameOnCollision {
		t.Errorf("同じフォルダへのコピーのグループ = %+v", plan.groups[1])
	}
}

func TestFileOps_存在しないパスだけなら対象が無い扱い(t *testing.T) {
	f := newFileOpsFixture(t)

	if got := run(t, false, f.dst, []string{f.pathOf("src/missing.txt")}, fileOpsQuiet).Code; got != opNothing {
		t.Fatalf("code = %d, want opNothing", got)
	}
}

func TestFileOps_同名のファイルを残したときはスキップとして数える(t *testing.T) {
	f := newFileOpsFixture(t)
	// コピー先の方が新しければ残す（FOFXKeepNewerFile）。ダイアログでスキップを選んだときと同じく、何もせずに終わる
	a := f.file("src/a.txt", "old")
	b := f.file("src/b.txt", "new")
	f.file("dst/a.txt", "dst is newer")

	result := run(t, false, f.dst, []string{a, b}, fileOpsQuiet|fofNoConfirmation|fofxKeepNewerFile)

	want := OpResult{Code: opDone, Succeeded: 1, Skipped: 1}
	if result != want {
		t.Fatalf("got %+v, want %+v", result, want)
	}
	content, _ := os.ReadFile(f.pathOf("dst/a.txt"))
	if string(content) != "dst is newer" {
		t.Errorf("dst/a.txt = %q", content)
	}
}

func TestFileOps_同名のファイルを置き換えたときはできた件数に数える(t *testing.T) {
	f := newFileOpsFixture(t)
	a := f.file("src/a.txt", "new")
	f.file("dst/a.txt", "old")

	result := run(t, false, f.dst, []string{a}, fileOpsQuiet|fofNoConfirmation)

	want := OpResult{Code: opDone, Succeeded: 1}
	if result != want {
		t.Fatalf("got %+v, want %+v", result, want)
	}
	content, _ := os.ReadFile(f.pathOf("dst/a.txt"))
	if string(content) != "new" {
		t.Errorf("dst/a.txt = %q", content)
	}
}

func TestFileOps_コピー先が無ければ失敗する(t *testing.T) {
	f := newFileOpsFixture(t)
	a := f.file("src/a.txt", "a")

	if got := run(t, false, f.pathOf("missing"), []string{a}, fileOpsQuiet).Code; got != opFailed {
		t.Fatalf("code = %d, want opFailed", got)
	}
}

func TestFileOps_存在しない項目は失敗として数える(t *testing.T) {
	f := newFileOpsFixture(t)
	a := f.file("src/a.txt", "a")

	result := run(t, false, f.dst, []string{a, f.pathOf("src/missing.txt")}, fileOpsQuiet)
	want := OpResult{Code: opDone, Succeeded: 1, Errors: 1}
	if result != want {
		t.Fatalf("got %+v, want %+v", result, want)
	}
}

func TestFileOps_異なるフォルダの同名ファイルは別名にしない(t *testing.T) {
	f := newFileOpsFixture(t)
	same := f.file("dst/same.txt", "same")
	other := f.file("src/other.txt", "new")
	f.file("dst/other.txt", "old")

	result := run(t, false, f.dst, []string{same, other}, fileOpsQuiet|fofNoConfirmation)
	want := OpResult{Code: opDone, Succeeded: 2}
	if result != want {
		t.Fatalf("got %+v, want %+v", result, want)
	}
	content, _ := os.ReadFile(f.pathOf("dst/other.txt"))
	if string(content) != "new" {
		t.Errorf("dst/other.txt = %q", content)
	}
	entries, err := os.ReadDir(f.dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}
}

func TestFileOps_全件移動した場合だけクリップボードを消す(t *testing.T) {
	cases := []struct {
		result OpResult
		count  int
		want   bool
	}{
		{OpResult{Code: opDone, Succeeded: 2}, 2, true},
		{OpResult{Code: opDone, Succeeded: 1, Skipped: 1}, 2, false},
		{OpResult{Code: opDone, Succeeded: 1, Errors: 1}, 2, false},
		{OpResult{Code: opAborted, Succeeded: 2}, 2, false},
	}
	for _, c := range cases {
		if got := shouldClearClipboard(c.result, c.count); got != c.want {
			t.Errorf("shouldClearClipboard(%+v, %d) = %v, want %v", c.result, c.count, got, c.want)
		}
	}
}

func TestFileOps_先の操作でできたものがあれば後の失敗は途中失敗にする(t *testing.T) {
	// 1 回目で 2 件できた後、3 件を渡した 2 回目が件数なしで失敗した（パスを解決できない など）
	total, stop := addResults(OpResult{Code: opDone, Succeeded: 2}, OpResult{Code: opFailed}, 3)

	want := OpResult{Code: opPartial, Succeeded: 2, Errors: 3}
	if total != want || !stop {
		t.Fatalf("got (%+v, %v), want (%+v, true)", total, stop, want)
	}
}

func TestFileOps_失敗の件数は進み具合の通知で数えた分と重ねない(t *testing.T) {
	total, _ := addResults(OpResult{Code: opDone, Succeeded: 1}, OpResult{Code: opFailed, Errors: 2}, 3)

	want := OpResult{Code: opPartial, Succeeded: 1, Errors: 3}
	if total != want {
		t.Fatalf("got %+v, want %+v", total, want)
	}
}

func TestFileOps_できたものが無いまま失敗したら全体を失敗にして止める(t *testing.T) {
	total, stop := addResults(OpResult{Code: opDone, Skipped: 1}, OpResult{Code: opFailed}, 2)

	if total.Code != opFailed || !stop {
		t.Fatalf("got (code=%d, stop=%v), want (opFailed, true)", total.Code, stop)
	}
}

func TestFileOps_取り消されたら件数を足して止める(t *testing.T) {
	total, stop := addResults(OpResult{Code: opDone, Succeeded: 2}, OpResult{Code: opAborted, Succeeded: 1}, 3)

	want := OpResult{Code: opAborted, Succeeded: 3}
	if total != want || !stop {
		t.Fatalf("got (%+v, %v), want (%+v, true)", total, stop, want)
	}
}

func TestFileOps_途中の失敗は未処理を数えて中断する(t *testing.T) {
	batch := operationResult(-1, false, 4, 1, 1, 1)
	want := OpResult{Code: opPartial, Succeeded: 1, Skipped: 1, Errors: 2}
	if batch != want {
		t.Fatalf("got %+v, want %+v", batch, want)
	}
	total, stop := addResults(OpResult{Code: opDone}, batch, 4)
	if total != want || !stop {
		t.Fatalf("got (%+v, %v), want (%+v, true)", total, stop, want)
	}
}

func TestFileOps_項目ごとの成功スキップ失敗を返す(t *testing.T) {
	f := newFileOpsFixture(t)
	a := f.file("src/a.txt", "old")
	b := f.file("src/b.txt", "new")
	f.file("dst/a.txt", "dst is newer")
	missing := f.pathOf("src/missing.txt")
	type outcome struct {
		result OpResult
		items  []operationItem
	}
	got, err := testutil.StaRun(func() (outcome, error) {
		r, items := executeDetailed(false, f.dst, []string{a, b, missing}, fileOpsQuiet|fofNoConfirmation|fofxKeepNewerFile)
		return outcome{r, items}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []operationItem{{a, "skipped"}, {b, "done"}, {missing, "error"}}
	if len(got.items) != len(want) {
		t.Fatalf("items = %+v", got.items)
	}
	for i := range want {
		if got.items[i] != want[i] {
			t.Errorf("items[%d] = %+v, want %+v", i, got.items[i], want[i])
		}
	}
}

func TestFileOps_完了以外の項目だけを状態と16進のパスで書く(t *testing.T) {
	var out strings.Builder
	writeDetails(&out, []operationItem{
		{`C:\a.txt`, "done"},
		{`C:\日本語.txt`, "skipped"},
		{`C:\b.txt`, "pending"},
	})
	want := "\nskipped " + hex.EncodeToString([]byte(`C:\日本語.txt`)) + "\npending " + hex.EncodeToString([]byte(`C:\b.txt`))
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestFileOps_取り消しと失敗の結果を見分ける(t *testing.T) {
	for _, c := range []struct {
		name    string
		hr      int32
		aborted bool
		want    OpResult
	}{
		{"完了", 0, false, OpResult{Code: opDone, Succeeded: 2}},
		{"中止の通知", 0, true, OpResult{Code: opAborted, Succeeded: 2}},
		{"ユーザーの取り消し", eUserCancelled, false, OpResult{Code: opAborted, Succeeded: 2}},
		{"ERROR_CANCELLED", hresultErrorCancelled, false, OpResult{Code: opAborted, Succeeded: 2}},
		{"できたものがあれば途中失敗", -1, false, OpResult{Code: opPartial, Succeeded: 2, Errors: 1}},
	} {
		if got := operationResult(c.hr, c.aborted, 3, 2, 0, 0); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
	if got := operationResult(-1, false, 2, 0, 0, 2); got.Code != opFailed {
		t.Errorf("できたものが無い失敗: got %+v", got)
	}
}

func TestFileOps_開始前の失敗は未処理として返す(t *testing.T) {
	f := newFileOpsFixture(t)
	a := f.file("src/a.txt", "a")
	_, items := executeDetailed(false, f.pathOf("missing"), []string{a}, fileOpsQuiet)
	if len(items) != 1 || items[0] != (operationItem{a, "pending"}) {
		t.Fatalf("items = %+v", items)
	}
}

func TestShellItemResolver_複数のフォルダの項目を正しいパスに解決する(t *testing.T) {
	tmp := normalizeForSink(t.TempDir())
	paths := []string{filepath.VolumeName(tmp) + `\`}
	for _, name := range []string{`a\1.txt`, `a\日本語 ％ & ;,=.txt`, `a\%TEMP%.txt`, `a\.hidden`, `a\sub.dir`, `b\1.txt`, `b\[x] #1.txt`} {
		p := filepath.Join(tmp, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(name, ".dir") {
			if err := os.Mkdir(p, 0o777); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(p, nil, 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	got, err := testutil.StaRun(func() ([]string, error) {
		resolver := shellItemResolver{}
		defer resolver.release()
		var got []string
		for _, p := range paths {
			item, err := resolver.resolve(p)
			if err != nil {
				return nil, err
			}
			got = append(got, itemPath(unsafe.Pointer(item)))
			item.Release()
		}
		if _, err := resolver.resolve(filepath.Join(tmp, `a\missing.txt`)); err == nil {
			t.Error("無いファイルを解決できた")
		}
		return got, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, paths) {
		t.Fatalf("got  %q\nwant %q", got, paths)
	}
}
