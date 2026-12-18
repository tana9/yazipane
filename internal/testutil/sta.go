// Package testutil はテストだけで使う補助。
package testutil

import (
	"fmt"

	"github.com/tana9/yazipane/internal/interop"
)

// StaRun は COM のアパートメント要件（STA）を満たすため、専用のゴルーチンを OS スレッドに固定し、
// OLE を初期化してから action を実行する（IFileOperation などのシェルの COM は STA でしか動かない）。
//
// 結果は OleUninitialize が終わってから返す。プロセスで最後の OleUninitialize は COM 全体を止めるので、
// 終わる前に戻ると、次の StaRun のスレッドが停止中の COM を使うことがある。そのときシェルの内部で
// CO_E_SERVER_STOPPING（0x80080008）の C++ 例外が処理されず、プロセスごと 0xc0000409 で落ちる。
func StaRun[T any](action func() (T, error)) (T, error) {
	type result struct {
		value T
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		// staCall から戻った時点で後始末は済んでいる
		v, err := staCall(action)
		ch <- result{v, err}
	}()
	r := <-ch
	return r.value, r.err
}

// staCall は今のゴルーチンを OS スレッドに固定し、OLE の初期化から後始末までの間に action を実行する。
func staCall[T any](action func() (T, error)) (value T, err error) {
	defer func() {
		if r := recover(); r != nil {
			var zero T
			value, err = zero, fmt.Errorf("STA のスレッドで panic が起きました: %v", r)
		}
	}()
	end, err := interop.OleSession()
	if err != nil {
		return value, err
	}
	defer end()
	return action()
}
