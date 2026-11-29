package interop

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 右クリックメニュー・クリップボード・ファイル操作のダイアログの持ち主になる、見えないウィンドウ。

const (
	wsPopup        = 0x80000000
	wsExToolWindow = 0x80

	swpNoSize     = 0x1
	swpNoZOrder   = 0x4
	swpNoActivate = 0x10
)

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

var (
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procGetWindowRect    = user32.NewProc("GetWindowRect")
	procSetWindowPos     = user32.NewProc("SetWindowPos")

	// MenuMessageHandler は WndProc がメニュー関連のメッセージ（WM_INITMENUPOPUP 等）を横取りしたいときに
	// 差し込むフック。ShellMenu が自分のサブメニュー描画のために設定する（未設定なら素通りする）。
	MenuMessageHandler func(msg, wParam, lParam uintptr) (result uintptr, handled bool)

	wndProcCallback = windows.NewCallback(wndProc)
)

func wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if MenuMessageHandler != nil {
		if result, handled := MenuMessageHandler(msg, wParam, lParam); handled {
			return result
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

// CreateOwnerWindow は見えないオーナーウィンドウを作る。
func CreateOwnerWindow() (uintptr, error) {
	hInst, err := GetModuleHandle("")
	if err != nil {
		return 0, err
	}
	className, err := windows.UTF16PtrFromString("yazipane.menu")
	if err != nil {
		return 0, err
	}
	wc := wndClassEx{
		cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		lpfnWndProc:   wndProcCallback,
		hInstance:     hInst,
		lpszClassName: className,
	}
	// 2 回目以降は「登録済み」で失敗するが、クラスはそのまま使える
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		wsExToolWindow,
		uintptr(unsafe.Pointer(className)),
		0,
		wsPopup,
		0, 0, 0, 0,
		0, 0,
		hInst,
		0,
	)
	if hwnd == 0 {
		return 0, fmt.Errorf("ウィンドウを作成できません")
	}
	return hwnd, nil
}

// NewOwnerWindow は CreateOwnerWindow を呼び、成功したら後始末（DestroyWindow）の関数も返す
// （呼び出し側で defer cleanup() のように使う）。
func NewOwnerWindow() (hwnd uintptr, cleanup func(), err error) {
	hwnd, err = CreateOwnerWindow()
	if err != nil {
		return 0, nil, err
	}
	return hwnd, func() { DestroyWindow(hwnd) }, nil
}

// ForceForeground は前面に出す。yazi（バックグラウンドのプロセス）から起動されると SetForegroundWindow が
// 拒否されるので、前面ウィンドウのスレッドに入力を一時的に接続してから前面化する。
func ForceForeground(hwnd, current uintptr) {
	me := GetCurrentThreadId()
	var fgThread uint32
	if current != 0 {
		fgThread, _ = GetWindowThreadProcessId(current)
	}
	if fgThread != 0 && fgThread != me {
		AttachThreadInput(me, fgThread, true)
		SetForegroundWindow(hwnd)
		AttachThreadInput(me, fgThread, false)
	} else {
		SetForegroundWindow(hwnd)
	}
}

// CenterOn はオーナーウィンドウ（大きさ 0）を target の中央に置く。ダイアログはオーナーを基準に表示される。
func CenterOn(owner, target uintptr) {
	if target == 0 {
		return
	}
	var rect RECT
	ret, _, _ := procGetWindowRect.Call(target, uintptr(unsafe.Pointer(&rect)))
	if ret == 0 {
		return
	}
	x := (rect.Left + rect.Right) / 2
	y := (rect.Top + rect.Bottom) / 2
	procSetWindowPos.Call(owner, 0, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
}
