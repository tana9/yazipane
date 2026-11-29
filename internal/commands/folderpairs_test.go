package commands

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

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
	for i := range MaxPairs {
		if err := SavePair(dir, "組"+strconv.Itoa(i), tmp, tmp); err != nil {
			t.Fatal(err)
		}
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
