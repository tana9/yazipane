package commands

import (
	"fmt"
	"time"

	"github.com/tana9/yazipane/internal/common"
)

// runWithTimeout は fn を別のゴルーチンで実行し、結果を待つ。timeout までに終わらなければ timedOut を true にして戻る
// （fn はプロセスの終了まで動き続けるので、途中までの結果が要るときは fn の側で共有の場所に書く）。
// fn の中の panic はエラーにして返す（runPluginCommand の recover は、ほかのゴルーチンの panic を捕まえられない）。
func runWithTimeout[T any](timeout time.Duration, fn func() (T, error)) (result T, timedOut bool, err error) {
	type outcome struct {
		value T
		err   error
	}
	ch := make(chan outcome, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				common.Write(fmt.Sprintf("unhandled in goroutine: %v", r))
				ch <- outcome{err: common.Errorf("予期しないエラーが発生しました: %v", r)}
			}
		}()
		v, err := fn()
		ch <- outcome{v, err}
	}()
	select {
	case o := <-ch:
		return o.value, false, o.err
	case <-time.After(timeout):
		var zero T
		return zero, true, nil
	}
}
