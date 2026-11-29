package commands

import (
	"os"
	"os/exec"

	"github.com/tana9/yazipane/internal/common"
)

// NewWindow は --new-window <左> <右>: 指定した左右のフォルダで、新しい yazipane を起動する。
func NewWindow(args []string) int {
	if len(args) != 2 {
		return writeCommandErr(common.Errorf("左右のフォルダを指定してください"))
	}
	exe, err := os.Executable()
	if err != nil {
		return writeCommandErr(common.Errorf("実行ファイルの場所が分かりません"))
	}
	// プラグインの出力パイプを新しいプロセスが引き継ぐと、ウィンドウ終了まで yazi が待ち続ける。
	// exec.Cmd は Stdout/Stderr が未設定（nil）だと null デバイスにつながるため、自動的に引き継がれない。
	cmd := exec.Command(exe, args[0], args[1])
	if err := cmd.Start(); err != nil {
		return writeCommandErr(common.Errorf("新しいウィンドウを起動できません"))
	}
	return 0
}
