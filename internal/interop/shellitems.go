package interop

import (
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
)

var iidIShellFolder = GUID("{000214E6-0000-0000-C000-000000000046}")

var (
	procSHBindToParent = shell32.NewProc("SHBindToParent")
	procILFindLastID   = shell32.NewProc("ILFindLastID")
)

// ShellItems はパスの一覧をシェルの項目（親フォルダの IShellFolder と子の PIDL）にする。
// 右クリックメニュー（IContextMenu）、クリップボード / ドラッグ（IDataObject）で共通に使う。
// シェルの UI オブジェクトは 1 つのフォルダの中身にしか作れないので、最初のパスと同じフォルダにあるものだけを対象にする。
type ShellItems struct {
	ParentDir string
	pidls     []uintptr
	children  []uintptr
	folder    unsafe.Pointer
}

// Count は対象になったパスの件数。
func (items *ShellItems) Count() int {
	return len(items.children)
}

// ParseShellItems はパスを解決する。失敗したときは error（メッセージはそのまま表示できる）。
func ParseShellItems(paths []string) (*ShellItems, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("パスが指定されていません")
	}

	first, err := filepath.Abs(paths[0])
	if err != nil {
		return nil, err
	}
	items := &ShellItems{ParentDir: filepath.Dir(first)}

	for _, raw := range paths {
		full, err := filepath.Abs(raw)
		if err != nil {
			items.Dispose()
			return nil, err
		}
		if len(items.children) > 0 && !strings.EqualFold(filepath.Dir(full), items.ParentDir) {
			continue
		}

		pidl, hr := SHParseDisplayName(full)
		if hr < 0 {
			items.Dispose()
			return nil, fmt.Errorf("パスを解決できません: %s (0x%08X)", full, uint32(hr))
		}
		items.pidls = append(items.pidls, pidl)

		if len(items.children) == 0 {
			folder, last, hr := shBindToParent(pidl)
			if hr < 0 {
				items.Dispose()
				return nil, Check(hr)
			}
			items.folder = folder
			items.children = append(items.children, last)
		} else {
			items.children = append(items.children, ilFindLastID(pidl))
		}
	}
	return items, nil
}

// GetUIObject は IShellFolder::GetUIObjectOf（vtable[10]）で IContextMenu / IDataObject などを作る。
// 呼び出し側で Release する。
func (items *ShellItems) GetUIObject(hwnd uintptr, iid windows.GUID) (unsafe.Pointer, error) {
	var result unsafe.Pointer
	iidWin32 := syscall.GUID(iid)
	hr := (*win32.IShellFolder)(items.folder).GetUIObjectOf(
		win32.HWND(hwnd), uint32(len(items.children)), (**win32.ITEMIDLIST)(unsafe.Pointer(&items.children[0])),
		&iidWin32, nil, unsafe.Pointer(&result))
	if err := Check(int32(hr)); err != nil {
		return nil, err
	}
	return result, nil
}

// Dispose は保持しているシェルのリソースを解放する。
func (items *ShellItems) Dispose() {
	if items.folder != nil {
		Release(items.folder)
		items.folder = nil
	}
	for _, p := range items.pidls {
		windows.CoTaskMemFree(unsafe.Pointer(p))
	}
	items.pidls = nil
	items.children = nil
}

func shBindToParent(pidl uintptr) (folder unsafe.Pointer, lastID uintptr, hr int32) {
	iid := iidIShellFolder
	r, _, _ := procSHBindToParent.Call(pidl, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&folder)), uintptr(unsafe.Pointer(&lastID)))
	return folder, lastID, int32(r)
}

func ilFindLastID(pidl uintptr) uintptr {
	r, _, _ := procILFindLastID.Call(pidl)
	return r
}
