package commands

import (
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/launch"
)

// restartTimeout は、開き直したウィンドウが出るのを待つ時間。
// ランチャー自身が設定の生成（最大 10 秒）と WezTerm の起動を待つので、長めにする。
const restartTimeout = 45 * time.Second

// NewWindow は --new-window <左> <右>: 指定した左右のフォルダで、新しい yazipane を起動する。
func NewWindow(args []string) int {
	_, err := startWindow(args, false)
	if err != nil {
		return writeCommandErr(err)
	}
	return 0
}

// Restart は --restart <左> <右>: NewWindow と同じく起動し、新しいウィンドウが出るまで待つ。
// 呼び出し側（main.lua）は、終了コードが 0 のときだけ古いウィンドウを閉じる。
func Restart(args []string) int {
	cmd, err := startWindow(args, os.Getenv("YAZIPANE_DEBUG") == "1")
	if err != nil {
		return writeCommandErr(err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	stateDir, pid := os.Getenv("YAZIPANE_STATE_DIR"), cmd.Process.Pid
	if !waitReady(func() bool { return launch.WindowReady(stateDir, pid) }, exited, restartTimeout, 100*time.Millisecond) {
		return writeCommandErr(common.Errorf("新しいウィンドウが開かなかったため、今のウィンドウを残します"))
	}
	return 0
}

// startWindow は自分自身をランチャーとして起動する。
func startWindow(dirs []string, debug bool) (*exec.Cmd, error) {
	if len(dirs) != 2 {
		return nil, common.Errorf("左右のフォルダを指定してください")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, common.Errorf("実行ファイルの場所が分かりません")
	}
	var args []string
	if debug {
		args = append(args, "--debug")
	}
	// プラグインの出力パイプを新しいプロセスが引き継ぐと、ウィンドウ終了まで yazi が待ち続ける。
	// exec.Cmd は Stdout/Stderr が未設定（nil）だと null デバイスにつながるため、自動的に引き継がれない。
	cmd := exec.Command(exe, append(args, dirs...)...)
	// yazi はプラグインから起動したコマンドをジョブに入れ、終わると子孫もすべて終了させる。
	// 自分の子として起動すると新しいウィンドウまで閉じられるので、ジョブの外にいる yazi を親にして起動する。
	parent, err := windows.OpenProcess(windows.PROCESS_CREATE_PROCESS|windows.PROCESS_DUP_HANDLE, false, uint32(os.Getppid()))
	if err != nil {
		return nil, common.Errorf("新しいウィンドウを起動できません（呼び出し元の yazi が見つかりません）")
	}
	defer windows.CloseHandle(parent)
	cmd.SysProcAttr = &syscall.SysProcAttr{ParentProcess: syscall.Handle(parent)}
	if err := cmd.Start(); err != nil {
		return nil, common.Errorf("新しいウィンドウを起動できません")
	}
	return cmd, nil
}

// waitReady は ready が true になるまで待つ。先に exited が閉じるか timeout を過ぎたら false。
func waitReady(ready func() bool, exited <-chan struct{}, timeout, interval time.Duration) bool {
	deadline := time.After(timeout)
	for {
		if ready() {
			return true
		}
		select {
		case <-exited:
			return false
		case <-deadline:
			return false
		case <-time.After(interval):
		}
	}
}
