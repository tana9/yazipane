package interop

import (
	"runtime"
	"testing"

	"golang.org/x/sys/windows"
)

func TestOleSession_MTAで初期化済みなら失敗する(t *testing.T) {
	done := make(chan error, 1)
	// 結果は後始末まで済ませてから送る（COM の停止中に次のテストが COM を使うと落ちるため。testutil.StaRun を参照）
	go func() {
		done <- func() error {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil {
				return err
			}
			defer windows.CoUninitialize()
			cleanup, err := OleSession()
			if cleanup != nil {
				cleanup()
			}
			if err == nil {
				return windows.ERROR_INVALID_DATA
			}
			return nil
		}()
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
