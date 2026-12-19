package commands

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tana9/yazipane/internal/common"
)

// TestMain はこのパッケージのテスト全体で、サブコマンドがユーザー向けに書くエラーを捨てる
// （失敗するはずの操作を確かめるテストの出力が、テストの結果に混ざらないように）。
func TestMain(m *testing.M) {
	errOut = io.Discard
	os.Exit(m.Run())
}

func TestWriteErr_メッセージだけを改行なしで書く(t *testing.T) {
	var out strings.Builder
	errOut = &out
	defer func() { errOut = io.Discard }()
	if code := writeCommandErr(common.Errorf("失敗しました")); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if out.String() != "失敗しました" {
		t.Fatalf("got %q", out.String())
	}
}

func TestFolderPairs_復元履歴を記録し最近使った順に並べる(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "pairs")
	for _, name := range []string{"a", "b", "c"} {
		if err := SavePair(dir, name, tmp, tmp); err != nil {
			t.Fatal(err)
		}
	}
	for i, name := range []string{"b", "c"} {
		if err := MarkPairUsed(dir, name); err != nil {
			t.Fatal(err)
		}
		key, _ := pairKey(name)
		stamp := time.Unix(int64(100+i), 0)
		if err := os.Chtimes(filepath.Join(dir, "recent", key), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	pairs, err := ListPairs(dir)
	if err != nil {
		t.Fatal(err)
	}
	sortRecentPairs(dir, pairs)
	if pairs[0].Name != "c" || pairs[1].Name != "b" || pairs[2].Name != "a" {
		t.Fatalf("unexpected order: %v", pairs)
	}
	if err := DeletePair(dir, "c"); err != nil {
		t.Fatal(err)
	}
	key, _ := pairKey("c")
	if _, err := os.Stat(filepath.Join(dir, "recent", key)); !os.IsNotExist(err) {
		t.Fatalf("履歴が残った: %v", err)
	}
	if err := MarkPairUsed(dir, "c"); err == nil {
		t.Fatal("削除した組の履歴を記録できた")
	}
}

func mkTestDir(t *testing.T, base, name string) string {
	t.Helper()
	p := filepath.Join(base, name)
	if err := os.MkdirAll(p, 0o777); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFolderPairs_名前付きで保存し上書きと削除ができる(t *testing.T) {
	tmp := t.TempDir()
	left := mkTestDir(t, tmp, "left")
	right := mkTestDir(t, tmp, "right")
	dir := filepath.Join(tmp, "pairs")

	if err := SavePair(dir, "仕事", left, right); err != nil {
		t.Fatal(err)
	}
	pairs, err := ListPairs(dir)
	if err != nil || len(pairs) != 1 || pairs[0] != (Pair{"仕事", left, right}) {
		t.Fatalf("got %v, err %v", pairs, err)
	}

	if err := SavePair(dir, "仕事", right, left); err != nil {
		t.Fatal(err)
	}
	pairs, err = ListPairs(dir)
	if err != nil || len(pairs) != 1 || pairs[0] != (Pair{"仕事", right, left}) {
		t.Fatalf("got %v, err %v", pairs, err)
	}

	if err := DeletePair(dir, "仕事"); err != nil {
		t.Fatal(err)
	}
	pairs, err = ListPairs(dir)
	if err != nil || len(pairs) != 0 {
		t.Fatalf("got %v, err %v", pairs, err)
	}
}

func TestFolderPairs_壊れたファイルは飛ばして一覧と保存を続ける(t *testing.T) {
	tmp := t.TempDir()
	left := mkTestDir(t, tmp, "left")
	right := mkTestDir(t, tmp, "right")
	dir := filepath.Join(tmp, "pairs")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "BROKEN.txt"), []byte("名前だけ\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := SavePair(dir, "仕事", left, right); err != nil {
		t.Fatal(err)
	}
	pairs, skipped, err := readPairs(dir)
	if err != nil || skipped != 1 || len(pairs) != 1 || pairs[0] != (Pair{"仕事", left, right}) {
		t.Fatalf("got %v, skipped %d, err %v", pairs, skipped, err)
	}
}

func TestPairExists_英字以外の大文字小文字も同じ名前とみなす(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "pairs")
	if err := SavePair(dir, "Ｗｏｒｋ", tmp, tmp); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"ｗｏｒｋ": true, "Ｗｏｒｋ": true, "work": false, "仕事": false} {
		if got, err := PairExists(dir, name); err != nil || got != want {
			t.Errorf("%s: got %v, err %v", name, got, err)
		}
	}
	if _, err := PairExists(dir, ""); err == nil {
		t.Fatal("空の名前でエラーにならない")
	}
}

func TestPairExists_旧版のファイルも上書き対象として見つける(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "pairs")
	writeLegacyPair(t, dir, "Work", tmp, tmp)
	if got, err := PairExists(dir, "Work"); err != nil || !got {
		t.Fatalf("got %v, err %v", got, err)
	}
}

func TestFolderPairs_不正な名前や存在しないフォルダは保存しない(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "pairs")
	if err := SavePair(dir, "名前\n改行", tmp, tmp); err == nil {
		t.Fatal("expected error")
	}
	if err := SavePair(dir, "名前", tmp, filepath.Join(tmp, "missing")); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("dir should not exist")
	}
}

func TestFolderPairs_名前をファイルパスとして扱わない(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "pairs")
	name := `..\外側`
	if err := SavePair(dir, name, tmp, tmp); err != nil {
		t.Fatal(err)
	}
	pairs, err := ListPairs(dir)
	if err != nil || len(pairs) != 1 || pairs[0].Name != name {
		t.Fatalf("got %v, err %v", pairs, err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "外側")); err == nil {
		t.Fatal("should not create file outside")
	}
}

func TestFolderPairs_名前の大文字小文字を区別しない(t *testing.T) {
	tmp := t.TempDir()
	left := mkTestDir(t, tmp, "left")
	right := mkTestDir(t, tmp, "right")
	dir := filepath.Join(tmp, "pairs")

	if err := SavePair(dir, "work", left, right); err != nil {
		t.Fatal(err)
	}
	if err := SavePair(dir, "Work", right, left); err != nil {
		t.Fatal(err)
	}
	pairs, err := ListPairs(dir)
	if err != nil || len(pairs) != 1 || pairs[0] != (Pair{"Work", right, left}) {
		t.Fatalf("got %v, err %v", pairs, err)
	}
	if err := MarkPairUsed(dir, "WORK"); err != nil {
		t.Fatal(err)
	}
	if err := DeletePair(dir, "wOrK"); err != nil {
		t.Fatal(err)
	}
	if pairs, err := ListPairs(dir); err != nil || len(pairs) != 0 {
		t.Fatalf("got %v, err %v", pairs, err)
	}
}

// writeLegacyPair は旧版（大文字・小文字を区別したファイル名）の形で組を書く。
func writeLegacyPair(t *testing.T, dir, name, left, right string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "recent"), 0o777); err != nil {
		t.Fatal(err)
	}
	key := hashPairName(name)
	if err := os.WriteFile(filepath.Join(dir, key), []byte(name+"\n"+left+"\n"+right+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return key
}

func TestFolderPairs_旧版のファイルを移して使う(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "pairs")
	legacy := writeLegacyPair(t, dir, "Work", tmp, tmp)
	if err := os.WriteFile(filepath.Join(dir, "recent", legacy), nil, 0o666); err != nil {
		t.Fatal(err)
	}

	if err := MarkPairUsed(dir, "Work"); err != nil {
		t.Fatal(err)
	}
	key, _ := pairKey("Work")
	for _, p := range []string{filepath.Join(dir, key), filepath.Join(dir, "recent", key)} {
		if !fileExists(p) {
			t.Fatalf("移されていない: %s", p)
		}
	}
	if fileExists(filepath.Join(dir, legacy)) {
		t.Fatal("旧版のファイルが残った")
	}
	if err := DeletePair(dir, "work"); err != nil {
		t.Fatal(err)
	}
}

func TestFolderPairs_大文字小文字だけ違う旧版の組は名前が一致する方を使う(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "pairs")
	writeLegacyPair(t, dir, "work", tmp, tmp)
	other := mkTestDir(t, tmp, "other")
	writeLegacyPair(t, dir, "Work", other, other)

	if err := DeletePair(dir, "Work"); err != nil {
		t.Fatal(err)
	}
	pairs, err := ListPairs(dir)
	if err != nil || len(pairs) != 1 || pairs[0] != (Pair{"work", tmp, tmp}) {
		t.Fatalf("got %v, err %v", pairs, err)
	}
}

func TestFolderPairs_上限を超える新規保存は失敗し既存の上書きはできる(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "pairs")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	for i := range MaxPairs - 1 {
		name := "組" + strconv.Itoa(i)
		key, err := pairKey(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, key), []byte(name+"\n"+tmp+"\n"+tmp+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := SavePair(dir, "最後", tmp, tmp); err != nil {
		t.Fatal(err)
	}
	if err := SavePair(dir, "追加", tmp, tmp); err == nil {
		t.Fatal("expected error")
	}
	if err := SavePair(dir, "組0", tmp, tmp); err != nil {
		t.Fatal(err)
	}
	pairs, err := ListPairs(dir)
	if err != nil || len(pairs) != MaxPairs {
		t.Fatalf("got %d pairs, err %v", len(pairs), err)
	}
}

func TestFilterPairs_大文字小文字と全角英字を区別せず部分一致で選ぶ(t *testing.T) {
	for query, want := range map[string]int{"work": 2, "ＷＯＲＫ": 1, "仕事": 1, "": 3, "無い": 0} {
		pairs := []Pair{{Name: "Work A"}, {Name: "仕事ｗｏｒｋ"}, {Name: "homework"}}
		if got := filterPairs(pairs, query); len(got) != want {
			t.Errorf("%q: %v", query, got)
		}
	}
}
