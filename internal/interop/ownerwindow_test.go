package interop

import (
	"runtime"
	"testing"
	"unsafe"
)

var (
	procIsWindow     = user32.NewProc("IsWindow")
	procSendMessageW = user32.NewProc("SendMessageW")
)

// ウィンドウはスレッドが持ち主なので、作成からメッセージの送信・破棄までを同じスレッドで行う。

func TestNewOwnerWindow_作成し後始末で破棄する(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hwnd, cleanup, err := NewOwnerWindow()
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		t.Fatal("ウィンドウが無い")
	}
	if IsWindowVisible(hwnd) {
		t.Error("見えるウィンドウになっている")
	}
	// 2 回目はクラスの登録に失敗するが、登録済みのクラスで作れる
	second, cleanupSecond, err := NewOwnerWindow()
	if err != nil {
		t.Fatal(err)
	}
	cleanupSecond()
	cleanup()
	for _, h := range []uintptr{hwnd, second} {
		if r, _, _ := procIsWindow.Call(h); r != 0 {
			t.Error("破棄されていない")
		}
	}
}

func TestCenterOn_対象のウィンドウの中央に置く(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	owner, cleanupOwner, err := NewOwnerWindow()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupOwner()
	target, cleanupTarget, err := NewOwnerWindow()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupTarget()
	procSetWindowPos.Call(target, 0, 100, 200, 300, 400, swpNoZOrder|swpNoActivate)

	CenterOn(owner, target)
	var rect RECT
	procGetWindowRect.Call(owner, uintptr(unsafe.Pointer(&rect)))
	if rect.Left != 250 || rect.Top != 400 {
		t.Fatalf("got (%d, %d), want (250, 400)", rect.Left, rect.Top)
	}

	// 対象が無ければ動かさない
	CenterOn(owner, 0)
	procGetWindowRect.Call(owner, uintptr(unsafe.Pointer(&rect)))
	if rect.Left != 250 || rect.Top != 400 {
		t.Fatalf("動いた: (%d, %d)", rect.Left, rect.Top)
	}
}

func TestWndProc_メニューのメッセージを差し込んだ処理に渡す(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hwnd, cleanup, err := NewOwnerWindow()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	const wmApp = 0x8000
	var got []uintptr
	MenuMessageHandler = func(msg, wParam, lParam uintptr) (uintptr, bool) {
		if msg != wmApp {
			return 0, false
		}
		got = append(got, wParam, lParam)
		return 42, true
	}
	defer func() { MenuMessageHandler = nil }()

	if r, _, _ := procSendMessageW.Call(hwnd, wmApp, 1, 2); r != 42 {
		t.Fatalf("result = %d", r)
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("got %v", got)
	}

	// 処理しなかったメッセージは既定の処理に回る（WM_APP の既定の結果は 0）
	MenuMessageHandler = nil
	if r, _, _ := procSendMessageW.Call(hwnd, wmApp, 1, 2); r != 0 {
		t.Fatalf("result = %d", r)
	}
}
