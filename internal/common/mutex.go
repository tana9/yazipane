package common

import (
	"runtime"
	"time"

	"golang.org/x/sys/windows"
)

// WithNamedMutex は名前付きの Mutex（name は `Local\...`）を取ってから fn を実行する。
// 複数の yazipane のプロセスが同じファイルを同時に書き換えないために使う。
// timeout までに取れなければ fn を実行せずに timeoutErr を返す。前の持ち主が解放せずに終了していた場合も取れたものとする。
func WithNamedMutex(name string, timeout time.Duration, timeoutErr error, fn func() error) error {
	// Mutex の持ち主は OS のスレッド。待機から解放までの間にゴルーチンが別のスレッドへ移ると
	// ReleaseMutex が失敗し、プロセスの終了まで持ち続けてしまうため、スレッドを固定する。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	// 既に別のプロセスが作っていると、ハンドルは有効なまま ERROR_ALREADY_EXISTS も返る（待てばよい）
	h, err := windows.CreateMutex(nil, false, namePtr)
	if h == 0 {
		return err
	}
	defer windows.CloseHandle(h)

	const waitAbandoned = 0x80
	ret, waitErr := windows.WaitForSingleObject(h, uint32(timeout.Milliseconds()))
	if waitErr != nil || (ret != windows.WAIT_OBJECT_0 && ret != waitAbandoned) {
		return timeoutErr
	}
	defer windows.ReleaseMutex(h)
	return fn()
}
