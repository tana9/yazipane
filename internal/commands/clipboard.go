package commands

import (
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/interop"
)

// クリップボードのファイル一覧（CF_HDROP + Preferred DropEffect。エクスプローラーのコピー / 切り取りと同じ形式）。

const (
	cfHDROP = 15

	dropEffectCopy = 1
	dropEffectMove = 2
	dropEffectLink = 4
)

var (
	user32   = interop.User32
	shell32  = interop.Shell32
	kernel32 = interop.Kernel32

	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procRegisterClipboardFormatW   = user32.NewProc("RegisterClipboardFormatW")

	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	procGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	procGlobalFree   = kernel32.NewProc("GlobalFree")

	procDragQueryFileW = shell32.NewProc("DragQueryFileW")

	preferredDropEffect = mustUTF16Ptr("Preferred DropEffect")
)

func mustUTF16Ptr(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s)
	return p
}

// openClipboard はクリップボードを開く。ほかのアプリが開いていることがあるので少し待って再試行する。
func openClipboard(owner uintptr) bool {
	for range 20 {
		r, _, _ := procOpenClipboard.Call(owner)
		if r != 0 {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// readClipboardFiles はクリップボードのファイル一覧と、切り取り（移動）かどうかを返す。ファイルが無ければ空の一覧。
func readClipboardFiles() (files []string, move bool, sequence uint32, err error) {
	// クリップボードは、開いたスレッドで読み書きして閉じる必要がある（Go は途中でスレッドを移すことがある）
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if !openClipboard(0) {
		return nil, false, 0, fmt.Errorf("クリップボードを開けません（ほかのアプリが使用中です）")
	}
	defer procCloseClipboard.Call()

	hDrop, _, _ := procGetClipboardData.Call(cfHDROP)
	if hDrop == 0 {
		seq, _, _ := procGetClipboardSequenceNumber.Call()
		return nil, false, uint32(seq), nil
	}

	count, _, _ := procDragQueryFileW.Call(hDrop, 0xFFFFFFFF, 0, 0)
	for i := range count {
		length, _, _ := procDragQueryFileW.Call(hDrop, i, 0, 0)
		buf := make([]uint16, length+1)
		procDragQueryFileW.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), length+1)
		files = append(files, windows.UTF16ToString(buf[:length]))
	}

	fmtID, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(preferredDropEffect)))
	if fmtID != 0 {
		if hEffect, _, _ := procGetClipboardData.Call(fmtID); hEffect != 0 {
			if p, _, _ := procGlobalLock.Call(hEffect); p != 0 {
				move = *(*uint32)(unsafe.Pointer(p))&dropEffectMove != 0
				procGlobalUnlock.Call(hEffect)
			}
		}
	}
	seq, _, _ := procGetClipboardSequenceNumber.Call()
	return files, move, uint32(seq), nil
}

// clearClipboard はクリップボードを空にする（切り取ったファイルを貼り付けた後）。
func clearClipboard(sequence uint32) {
	// クリップボードは、開いたスレッドで読み書きして閉じる必要がある（Go は途中でスレッドを移すことがある）
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if sequence == 0 || !openClipboard(0) {
		return
	}
	defer procCloseClipboard.Call()
	if seq, _, _ := procGetClipboardSequenceNumber.Call(); clipboardUnchanged(sequence, uint32(seq)) {
		procEmptyClipboard.Call()
	}
}

func clipboardUnchanged(original, current uint32) bool {
	return original != 0 && original == current
}
