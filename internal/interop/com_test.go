package interop

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var testVtable [3]uintptr
var testObject [1]uintptr

func testQueryInterface(self unsafe.Pointer, iid *windows.GUID, out *unsafe.Pointer) uintptr {
	runtime.GC()
	if *iid != iidIShellFolder {
		return uintptr(0x80004002)
	}
	*out = self
	return 0
}

func TestQueryInterface_Goの引数と戻り値を渡す(t *testing.T) {
	testVtable[0] = windows.NewCallback(testQueryInterface)
	testObject[0] = uintptr(unsafe.Pointer(&testVtable[0]))
	iid := iidIShellFolder
	got, err := QueryInterface(unsafe.Pointer(&testObject[0]), &iid)
	if err != nil || got != unsafe.Pointer(&testObject[0]) {
		t.Fatalf("%p %v", got, err)
	}
	iid.Data1++
	if _, err := QueryInterface(unsafe.Pointer(&testObject[0]), &iid); err == nil {
		t.Fatal("不明な IID が成功した")
	}
}
