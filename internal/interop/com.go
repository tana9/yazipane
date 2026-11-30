package interop

import (
	"fmt"
	"syscall"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
)

// QueryInterface は IUnknown::QueryInterface（vtable[0]）を呼ぶ。
func QueryInterface(obj unsafe.Pointer, iid *windows.GUID) (unsafe.Pointer, error) {
	var out unsafe.Pointer
	iidWin32 := syscall.GUID(*iid)
	hr := int32((*win32.IUnknown)(obj).QueryInterface(&iidWin32, unsafe.Pointer(&out)))
	if err := Check(hr); err != nil {
		return nil, err
	}
	return out, nil
}

// Release は IUnknown::Release（vtable[2]）を呼ぶ。
func Release(obj unsafe.Pointer) uint32 {
	return (*win32.IUnknown)(obj).Release()
}

// Check は HRESULT が失敗（負）なら error にする。
func Check(hr int32) error {
	if hr < 0 {
		return fmt.Errorf("シェル操作に失敗しました (0x%08X)", uint32(hr))
	}
	return nil
}

// GUID は "{XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX}" 形式の文字列から windows.GUID を作る。
// 埋め込みの定数にしか使わないため、形式が誤っていればその場で panic する。
func GUID(s string) windows.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return g
}
