// Package testutil はテストだけで使う補助。
package testutil

import (
	"fmt"
	"runtime"

	"github.com/tana9/yazipane/internal/interop"
)

// StaRun は COM のアパートメント要件（STA）を満たすため、専用のゴルーチンを OS スレッドに固定し、
// OLE を初期化してから action を実行する（IFileOperation などのシェルの COM は STA でしか動かない）。
func StaRun[T any](action func() (T, error)) (T, error) {
	type result struct {
		value T
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer func() {
			if r := recover(); r != nil {
				var zero T
				ch <- result{zero, fmt.Errorf("STA のスレッドで panic が起きました: %v", r)}
			}
		}()
		if err := interop.OleInitialize(); err != nil {
			var zero T
			ch <- result{zero, err}
			return
		}
		defer interop.OleUninitialize()
		v, err := action()
		ch <- result{v, err}
	}()
	r := <-ch
	return r.value, r.err
}
