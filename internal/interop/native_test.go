package interop

import (
	"runtime"
	"testing"

	"golang.org/x/sys/windows"
)

func TestOleSession_MTAで初期化済みなら失敗する(t *testing.T) {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil {
			done <- err
			return
		}
		defer windows.CoUninitialize()
		cleanup, err := OleSession()
		if cleanup != nil {
			cleanup()
		}
		if err == nil {
			done <- windows.ERROR_INVALID_DATA
			return
		}
		done <- nil
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
