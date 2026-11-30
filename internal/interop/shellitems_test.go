package interop_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tana9/yazipane/internal/interop"
	"github.com/tana9/yazipane/internal/testutil"
)

type parseResult struct {
	Count     int
	ParentDir string
}

func parse(paths ...string) (parseResult, error) {
	return testutil.StaRun(func() (parseResult, error) {
		items, err := interop.ParseShellItems(paths)
		if err != nil {
			return parseResult{}, err
		}
		defer items.Dispose()
		return parseResult{items.Count(), items.ParentDir}, nil
	})
}

func writeTestFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestShellItems_同じフォルダのものをまとめる(t *testing.T) {
	tmp := t.TempDir()
	a := writeTestFile(t, filepath.Join(tmp, "dir", "a.txt"), "a")
	b := writeTestFile(t, filepath.Join(tmp, "dir", "b.txt"), "b")

	got, err := parse(a, b)
	if err != nil {
		t.Fatal(err)
	}
	want := parseResult{2, filepath.Join(tmp, "dir")}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestShellItems_最初のパスと違うフォルダのものは外す(t *testing.T) {
	tmp := t.TempDir()
	a := writeTestFile(t, filepath.Join(tmp, "dir", "a.txt"), "a")
	other := writeTestFile(t, filepath.Join(tmp, "other", "c.txt"), "c")
	b := writeTestFile(t, filepath.Join(tmp, "dir", "b.txt"), "b")

	got, err := parse(a, other, b)
	if err != nil {
		t.Fatal(err)
	}
	want := parseResult{2, filepath.Join(tmp, "dir")}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestShellItems_フォルダも項目にできる(t *testing.T) {
	tmp := t.TempDir()
	sub := filepath.Join(tmp, "dir", "sub")
	if err := os.MkdirAll(sub, 0o777); err != nil {
		t.Fatal(err)
	}

	got, err := parse(sub + `\`)
	if err != nil {
		t.Fatal(err)
	}
	want := parseResult{1, filepath.Join(tmp, "dir")}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestShellItems_解決できないパスはエラー(t *testing.T) {
	tmp := t.TempDir()
	if _, err := parse(filepath.Join(tmp, "dir", "missing.txt")); err == nil {
		t.Error("expected error")
	}
}

func TestShellItems_パスが無ければエラー(t *testing.T) {
	if _, err := parse(); err == nil {
		t.Error("expected error")
	}
}
