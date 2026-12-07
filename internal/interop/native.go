// Package interop は複数のコマンドで使う Win32 / COM の共通部品。
//
// vtable やポインタ引数を uintptr に変換して syscall 経由で渡すコードが多く、
// go vet の unsafeptr 警告が出るが、x/sys/windows の LazyProc.Call も同じ手法を使っており、
// Go のメモリを参照する引数は syscall.SyscallN の引数式で uintptr に変換し、
// コンパイラが呼び出し中の参照と移動を管理できるようにする。構造体内のポインタも Go のポインタ型で保持する。
package interop

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	mbIconError       = 0x10
	mbIconInformation = 0x40
)

// DLL ハンドル。同じ DLL を何度も読み込まないよう、ほかのパッケージもこれを使う
// （windows.NewLazySystemDLL 自体は軽いが、文字列定数の重複を避けるため）。
var (
	User32   = windows.NewLazySystemDLL("user32.dll")
	Ole32    = windows.NewLazySystemDLL("ole32.dll")
	Shell32  = windows.NewLazySystemDLL("shell32.dll")
	Kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	Mpr      = windows.NewLazySystemDLL("mpr.dll")
)

// パッケージ内で使う短い別名
var (
	user32   = User32
	ole32    = Ole32
	shell32  = Shell32
	kernel32 = Kernel32

	procMessageBoxW = user32.NewProc("MessageBoxW")

	procOleInitialize            = ole32.NewProc("OleInitialize")
	procOleUninitialize          = ole32.NewProc("OleUninitialize")
	procSHParseDisplayName       = shell32.NewProc("SHParseDisplayName")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procDestroyWindow            = user32.NewProc("DestroyWindow")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetCurrentThreadId       = kernel32.NewProc("GetCurrentThreadId")
	procGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
)

// POINT は Win32 の POINT 構造体。
type POINT struct {
	X, Y int32
}

// RECT は Win32 の RECT 構造体。
type RECT struct {
	Left, Top, Right, Bottom int32
}

// OleInitialize は OLE（クリップボード・ドラッグ＆ドロップ等）をこのスレッドで初期化する。
func OleInitialize() error {
	hr, _, _ := procOleInitialize.Call(0)
	return Check(int32(hr))
}

// OleUninitialize は OleInitialize の後始末。
func OleUninitialize() {
	procOleUninitialize.Call()
}

// OleSession は、シェルの COM（IFileOperation 等）が要求する STA のスレッド親和性を満たすため
// 呼び出し元のゴルーチンを今の OS スレッドに固定してから OleInitialize を呼ぶ。
// 初期化に成功したときは後始末の関数を返す。
func OleSession() (func(), error) {
	runtime.LockOSThread()
	if err := OleInitialize(); err != nil {
		runtime.UnlockOSThread()
		return nil, err
	}
	return func() {
		OleUninitialize()
		runtime.UnlockOSThread()
	}, nil
}

// SHParseDisplayName はパス文字列を PIDL に変換し、HRESULT を返す。
func SHParseDisplayName(name string) (pidl uintptr, hr int32) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, -1
	}
	r, _, _ := procSHParseDisplayName.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&pidl)), 0, 0)
	return pidl, int32(r)
}

// GetForegroundWindow は現在の前面ウィンドウのハンドルを返す。
func GetForegroundWindow() uintptr {
	r, _, _ := procGetForegroundWindow.Call()
	return r
}

// SetForegroundWindow は指定したウィンドウを前面に出す。
func SetForegroundWindow(hwnd uintptr) bool {
	r, _, _ := procSetForegroundWindow.Call(hwnd)
	return r != 0
}

// GetWindowThreadProcessId はウィンドウを所有するスレッド ID（と任意でプロセス ID）を返す。
func GetWindowThreadProcessId(hwnd uintptr) (threadID, processID uint32) {
	r, _, _ := procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&processID)))
	return uint32(r), processID
}

// AttachThreadInput は 2 つのスレッドの入力状態を接続・解除する。
func AttachThreadInput(idAttach, idAttachTo uint32, attach bool) bool {
	a := uintptr(0)
	if attach {
		a = 1
	}
	r, _, _ := procAttachThreadInput.Call(uintptr(idAttach), uintptr(idAttachTo), a)
	return r != 0
}

// DestroyWindow は指定したウィンドウを破棄する。
func DestroyWindow(hwnd uintptr) bool {
	r, _, _ := procDestroyWindow.Call(hwnd)
	return r != 0
}

// IsWindowVisible は指定したウィンドウが表示されているか。
func IsWindowVisible(hwnd uintptr) bool {
	r, _, _ := procIsWindowVisible.Call(hwnd)
	return r != 0
}

// GetCurrentThreadId は現在のスレッド ID を返す。
func GetCurrentThreadId() uint32 {
	r, _, _ := procGetCurrentThreadId.Call()
	return uint32(r)
}

// GetModuleHandle は name（空文字なら自分自身）のモジュールハンドルを返す。
func GetModuleHandle(name string) (uintptr, error) {
	if name == "" {
		r, _, _ := procGetModuleHandleW.Call(0)
		return r, nil
	}
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	r, _, _ := procGetModuleHandleW.Call(uintptr(unsafe.Pointer(p)))
	return r, nil
}

func messageBox(message string, flags uintptr) {
	text, err := windows.UTF16PtrFromString(message)
	if err != nil {
		return
	}
	title, err := windows.UTF16PtrFromString("yazipane")
	if err != nil {
		return
	}
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), flags)
}

// ShowError は WinExe なのでコンソールが無いため、エラーをメッセージボックスで表示する。
func ShowError(message string) {
	messageBox(message, mbIconError)
}

// ShowInfo は通知メッセージをメッセージボックスで表示する。
func ShowInfo(message string) {
	messageBox(message, mbIconInformation)
}
