package interop_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"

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

func TestShellItems_ほかのアプリへ渡すデータに正しいパスが入る(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir")
	var want []string
	for _, name := range []string{"a.txt", "日本語 ％ & ;,=.txt", "%TEMP%.txt", ".hidden"} {
		want = append(want, writeTestFile(t, filepath.Join(dir, name), "x"))
	}
	got, err := testutil.StaRun(func() ([]string, error) {
		items, err := interop.ParseShellItems(want)
		if err != nil {
			return nil, err
		}
		defer items.Dispose()
		data, err := items.GetUIObject(0, interop.GUID("{0000010E-0000-0000-C000-000000000046}"))
		if err != nil {
			return nil, err
		}
		defer interop.Release(data)
		var array *win32.IShellItemArray
		hr := win32.SHCreateShellItemArrayFromDataObject((*win32.IDataObject)(data), &win32.IID_IShellItemArray, unsafe.Pointer(&array))
		if err := interop.Check(int32(hr)); err != nil {
			return nil, err
		}
		defer array.Release()
		var count uint32
		array.GetCount(&count)
		var names []string
		for i := range count {
			var item *win32.IShellItem
			array.GetItemAt(i, &item)
			var name win32.PWSTR
			item.GetDisplayName(win32.SIGDN_PARENTRELATIVEPARSING, &name)
			names = append(names, windows.UTF16PtrToString(name))
			windows.CoTaskMemFree(unsafe.Pointer(name))
			item.Release()
		}
		return names, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range want {
		want[i] = filepath.Base(want[i])
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
