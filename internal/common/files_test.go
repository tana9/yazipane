package common

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSyncDir_コピーしsrcに無いものは消す(t *testing.T) {
	tmp := t.TempDir()
	writeFile(t, filepath.Join(tmp, "src", "a.txt"), "a")
	writeFile(t, filepath.Join(tmp, "src", "sub", "b.txt"), "b")
	if err := os.MkdirAll(filepath.Join(tmp, "dst", "stale-dir"), 0o777); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(tmp, "dst", "stale.txt"), "x")

	if err := SyncDir(filepath.Join(tmp, "src"), filepath.Join(tmp, "dst")); err != nil {
		t.Fatal(err)
	}
	if got := mustReadFile(t, filepath.Join(tmp, "dst", "a.txt")); got != "a" {
		t.Errorf("a.txt = %q", got)
	}
	if got := mustReadFile(t, filepath.Join(tmp, "dst", "sub", "b.txt")); got != "b" {
		t.Errorf("sub/b.txt = %q", got)
	}
	if _, err := os.Stat(filepath.Join(tmp, "dst", "stale.txt")); err == nil {
		t.Error("stale.txt が残っている")
	}
	if _, err := os.Stat(filepath.Join(tmp, "dst", "stale-dir")); err == nil {
		t.Error("stale-dir が残っている")
	}
}

func TestSyncDir_ファイルとフォルダの種類が違えば置き換える(t *testing.T) {
	tmp := t.TempDir()
	writeFile(t, filepath.Join(tmp, "src", "was-file"), "now file")
	writeFile(t, filepath.Join(tmp, "src", "was-dir", "child.txt"), "c")
	// dst では逆の種類になっている
	if err := os.MkdirAll(filepath.Join(tmp, "dst", "was-file", "old"), 0o777); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(tmp, "dst", "was-dir"), "old file")

	if err := SyncDir(filepath.Join(tmp, "src"), filepath.Join(tmp, "dst")); err != nil {
		t.Fatal(err)
	}
	if got := mustReadFile(t, filepath.Join(tmp, "dst", "was-file")); got != "now file" {
		t.Errorf("was-file = %q", got)
	}
	if got := mustReadFile(t, filepath.Join(tmp, "dst", "was-dir", "child.txt")); got != "c" {
		t.Errorf("was-dir/child.txt = %q", got)
	}
}

func TestSyncDir_dst自体がファイルならフォルダに置き換える(t *testing.T) {
	tmp := t.TempDir()
	writeFile(t, filepath.Join(tmp, "src", "a.txt"), "a")
	writeFile(t, filepath.Join(tmp, "dst"), "file")

	if err := SyncDir(filepath.Join(tmp, "src"), filepath.Join(tmp, "dst")); err != nil {
		t.Fatal(err)
	}
	if got := mustReadFile(t, filepath.Join(tmp, "dst", "a.txt")); got != "a" {
		t.Errorf("a.txt = %q", got)
	}
}

func TestWriteIfChanged_内容が同じなら書き換えない(t *testing.T) {
	tmp := t.TempDir()
	path := writeFile(t, filepath.Join(tmp, "x.txt"), "same")
	before := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, before, before); err != nil {
		t.Fatal(err)
	}
	if err := WriteIfChanged(path, []byte("same")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(before) {
		t.Errorf("mtime changed: got %v, want %v", info.ModTime(), before)
	}
}

func TestWriteIfChanged_内容が違えば書き換え途中のフォルダも作る(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "new", "dir", "x.txt")
	if err := WriteIfChanged(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := WriteIfChanged(path, []byte("second")); err != nil {
		t.Fatal(err)
	}
	if got := mustReadFile(t, path); got != "second" {
		t.Errorf("got %q", got)
	}
}

func TestSameDir_大文字小文字と末尾の区切りの違いは同じとみなす(t *testing.T) {
	cases := [][2]string{
		{`C:\Work`, `c:\work\`},
		{`C:\Work\.`, `C:\work`},
	}
	for _, c := range cases {
		if !SameDir(c[0], c[1]) {
			t.Errorf("SameDir(%q, %q) = false, want true", c[0], c[1])
		}
	}
}

func TestSameDir_違うフォルダは違う(t *testing.T) {
	if SameDir(`C:\work`, `C:\work2`) {
		t.Error("SameDir(C:\\work, C:\\work2) = true, want false")
	}
}
