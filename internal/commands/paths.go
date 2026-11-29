package commands

import (
	"fmt"
	"os"

	"github.com/tana9/yazipane/internal/common"
)

// SameDir は --same-dir <パス1> <パス2>: 大文字小文字や区切り文字が異なっても同じフォルダなら 1 を返す。
func SameDir(args []string) int {
	if len(args) != 2 {
		return writeCommandErr(common.Errorf("使い方: --same-dir <パス1> <パス2>"))
	}
	if common.SameDir(args[0], args[1]) {
		fmt.Fprint(os.Stdout, "1")
	} else {
		fmt.Fprint(os.Stdout, "0")
	}
	return 0
}
