package interop

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// COM の vtable を直接呼ぶための補助。[ComImport] や組み込みの COM 相互運用は使わない。

// obj は COM（ネイティブ、GC 管理外）のメモリを指すため、ポインタ⇄uintptr の往復は安全。
func method(obj unsafe.Pointer, index int) uintptr {
	vtbl := *(*uintptr)(obj)
	return *(*uintptr)(unsafe.Pointer(vtbl + uintptr(index)*unsafe.Sizeof(uintptr(0))))
}

// Call は COM オブジェクトの vtable の index 番目のメソッドを呼ぶ（第一引数の this は自動で渡す）。
func Call(obj unsafe.Pointer, index int, args ...uintptr) uintptr {
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, uintptr(obj))
	all = append(all, args...)
	r1, _, _ := syscall.SyscallN(method(obj, index), all...)
	return r1
}

// HRESULT は Call の戻り値を HRESULT として解釈する。
func HRESULT(obj unsafe.Pointer, index int, args ...uintptr) int32 {
	return int32(Call(obj, index, args...))
}

// QueryInterface は IUnknown::QueryInterface（vtable[0]）を呼ぶ。
func QueryInterface(obj unsafe.Pointer, iid *windows.GUID) (unsafe.Pointer, error) {
	var out unsafe.Pointer
	hr := HRESULT(obj, 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	if err := Check(hr); err != nil {
		return nil, err
	}
	return out, nil
}

// Release は IUnknown::Release（vtable[2]）を呼ぶ。
func Release(obj unsafe.Pointer) uint32 {
	return uint32(Call(obj, 2))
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
