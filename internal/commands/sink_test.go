package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 進み具合の通知（IFileOperationProgressSink）の部品。実際のコピー / 移動での数え方は fileops_test.go で確かめる。

func TestSinkQueryInterface_対応するインターフェースだけ自分を返す(t *testing.T) {
	self := uintptr(0x1234)
	for _, c := range []struct {
		iid  windows.GUID
		hr   uintptr
		want uintptr
	}{
		{iidIUnknown, 0, self},
		{iidIFileOperationProgressSink, 0, self},
		{iidIDataObject, uintptr(uint32(eNoInterface)), 0},
	} {
		out := uintptr(0xdead)
		iid := c.iid
		hr := sinkQueryInterface(self, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&out)))
		if hr != c.hr || out != c.want {
			t.Errorf("%v: hr=0x%X out=0x%X", c.iid, hr, out)
		}
	}
}

func TestSinkPointer_vtableの先頭にIUnknownの関数がある(t *testing.T) {
	p := ensureSinkPointer()
	if p != ensureSinkPointer() {
		t.Fatal("呼ぶたびに別のオブジェクトになった")
	}
	vtable := *(*uintptr)(p)
	if vtable != uintptr(unsafe.Pointer(&sinkVtable)) || sinkVtable.QueryInterface == 0 || sinkVtable.PostCopyItem == 0 {
		t.Fatal("vtable が組み立てられていない")
	}
}

func TestNormalizeForSink_短い名前を長い名前にそろえる(t *testing.T) {
	long := filepath.Join(t.TempDir(), "とても長いフォルダの名前 with spaces")
	if err := os.MkdirAll(long, 0o777); err != nil {
		t.Fatal(err)
	}
	longPtr, err := windows.UTF16PtrFromString(long)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, windows.MAX_PATH)
	n, err := windows.GetShortPathName(longPtr, &buf[0], uint32(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	short := windows.UTF16ToString(buf[:n])
	if strings.EqualFold(short, long) {
		t.Skip("このドライブでは 8.3 形式の短い名前が作られない")
	}
	// %TEMP% 自体が短い名前（TANAKA~1 など）のこともあるので、両方を長い形式にそろえて比べる
	got, want := normalizeForSink(short), normalizeForSink(long)
	if !strings.EqualFold(got, want) || strings.Contains(got, "~") {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestNormalizeForSink_無いパスは絶対パスのまま返す(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing", "a.txt")
	if got := normalizeForSink(missing); !strings.EqualFold(got, missing) {
		t.Fatalf("got %q", got)
	}
}
