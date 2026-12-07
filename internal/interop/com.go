package interop

import (
	"fmt"
	"runtime"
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

// ComSession は呼び出し元のゴルーチンを今の OS スレッドに固定し、COM を STA で初期化する。
// OLE（クリップボード・ドラッグ）が要らないシェルの COM（IShellLink、IEnumShellItems など）に使う。
// 初期化に成功したとき（そのスレッドが初期化済みの S_FALSE を含む）は後始末の関数を返す。
func ComSession() (func(), error) {
	runtime.LockOSThread()
	// x/sys/windows の CoInitializeEx は S_FALSE も error にするので、HRESULT として判定し直す
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		if errno, ok := err.(syscall.Errno); !ok || Check(int32(errno)) != nil {
			runtime.UnlockOSThread()
			return nil, err
		}
	}
	return func() {
		windows.CoUninitialize()
		runtime.UnlockOSThread()
	}, nil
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
