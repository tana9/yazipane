package common

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestLog_ログを書けない場合も例外を外に出さない(t *testing.T) {
	tmp := t.TempDir()
	// フォルダの代わりにファイルを渡すと、フォルダを作れずログは無効になる
	file := writeFile(t, filepath.Join(tmp, "not-a-dir"), "")
	Enable(file, "test")
	Write("message")
}

func setCreationTime(t *testing.T, path string, when time.Time) {
	t.Helper()
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(pathPtr, windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	ft := windows.NsecToFiletime(when.UnixNano())
	if err := windows.SetFileTime(h, &ft, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLog_Prune_新しいものをkeep件だけ残す(t *testing.T) {
	tmp := t.TempDir()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 5 {
		dir := filepath.Join(tmp, "logs", "session"+string(rune('0'+i)))
		if err := os.MkdirAll(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		setCreationTime(t, dir, base.Add(time.Duration(i)*time.Minute))
	}
	Prune(filepath.Join(tmp, "logs"), 2)
	entries, err := os.ReadDir(filepath.Join(tmp, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	sort.Strings(left)
	want := []string{"session3", "session4"}
	if len(left) != len(want) || left[0] != want[0] || left[1] != want[1] {
		t.Errorf("got %v, want %v", left, want)
	}
}

func TestLog_Prune_フォルダが無くても例外を外に出さない(t *testing.T) {
	tmp := t.TempDir()
	Prune(filepath.Join(tmp, "missing"), 2)
}
