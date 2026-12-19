package common

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func BenchmarkSyncDir_変更なし(b *testing.B) {
	tmp := b.TempDir()
	src, dst := filepath.Join(tmp, "src"), filepath.Join(tmp, "dst")
	for i := 0; i < 500; i++ {
		path := filepath.Join(src, fmt.Sprintf("plugin-%02d", i/25), fmt.Sprintf("file-%03d.lua", i))
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("-- plugin\n"), 0o666); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := SyncDir(src, dst); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		if _, err := SyncDir(src, dst); err != nil {
			b.Fatal(err)
		}
	}
}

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

	if _, err := SyncDir(filepath.Join(tmp, "src"), filepath.Join(tmp, "dst")); err != nil {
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

func TestSyncDir_リンク先をコピーし循環を検出する(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	target := filepath.Join(tmp, "target")
	writeFile(t, filepath.Join(target, "a.txt"), "内容")
	if err := os.MkdirAll(src, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(src, "link")); err != nil {
		t.Skipf("リンクを作成できません: %v", err)
	}
	dst := filepath.Join(tmp, "dst")
	if _, err := SyncDir(src, dst); err != nil {
		t.Fatal(err)
	}
	if got := mustReadFile(t, filepath.Join(dst, "link", "a.txt")); got != "内容" {
		t.Fatal(got)
	}
	if err := os.Symlink(src, filepath.Join(target, "cycle")); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncDir(src, dst); err == nil {
		t.Fatal("循環を検出できません")
	}
}

func TestSyncDir_ファイルと共有リンクとリンク切れ(t *testing.T) {
	tmp := t.TempDir()
	src, target := filepath.Join(tmp, "src"), filepath.Join(tmp, "target")
	writeFile(t, filepath.Join(target, "file.txt"), "内容")
	if err := os.MkdirAll(src, 0o777); err != nil {
		t.Fatal(err)
	}
	for _, link := range []struct{ target, name string }{
		{target, "first"}, {target, "second"}, {filepath.Join(target, "file.txt"), "file.txt"},
	} {
		if err := os.Symlink(link.target, filepath.Join(src, link.name)); err != nil {
			t.Skipf("リンクを作成できません: %v", err)
		}
	}
	dst := filepath.Join(tmp, "dst")
	if _, err := SyncDir(src, dst); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first/file.txt", "second/file.txt", "file.txt"} {
		if got := mustReadFile(t, filepath.Join(dst, filepath.FromSlash(name))); got != "内容" {
			t.Fatal(name, got)
		}
	}
	if err := os.Symlink(filepath.Join(tmp, "missing"), filepath.Join(src, "broken")); err != nil {
		t.Fatal(err)
	}
	// 以前コピーしたものが残っていても、リンク切れになったら生成先から消す
	writeFile(t, filepath.Join(dst, "broken"), "前回のコピー")
	broken, err := SyncDir(src, dst)
	if err != nil || len(broken) != 1 || broken[0] != filepath.Join(src, "broken") {
		t.Fatalf("リンク切れ: %q %v", broken, err)
	}
	if _, err := os.Lstat(filepath.Join(dst, "broken")); !os.IsNotExist(err) {
		t.Fatalf("リンク切れの項目が残っている: %v", err)
	}
	if got := mustReadFile(t, filepath.Join(dst, "file.txt")); got != "内容" {
		t.Fatal(got)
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

	if _, err := SyncDir(filepath.Join(tmp, "src"), filepath.Join(tmp, "dst")); err != nil {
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

	if _, err := SyncDir(filepath.Join(tmp, "src"), filepath.Join(tmp, "dst")); err != nil {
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

func TestWriteIfChanged_置き換えに失敗しても元の内容を残す(t *testing.T) {
	path := writeFile(t, filepath.Join(t.TempDir(), "x.txt"), "元の内容")
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if err := WriteIfChanged(path, []byte("新しい内容")); err == nil {
		t.Fatal("置き換え失敗が必要")
	}
	if got := mustReadFile(t, path); got != "元の内容" {
		t.Fatalf("内容 = %q", got)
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
