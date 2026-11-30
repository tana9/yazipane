package commands

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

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
