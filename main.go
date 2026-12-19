// yazipane: WezTerm 上で yazi を左右 2 画面に並べて起動するランチャー。
//
// 使い方:
//
//	yazipane [--debug] [--reuse] [左ペインのディレクトリ] [右ペインのディレクトリ]
//	yazipane --register | --unregister
//
// 引数の先頭が下の pluginCommands にあるものは、yazi のプラグインから呼ばれるサブコマンド
// （internal/commands/ 以下）。それ以外はランチャーとして WezTerm を起動する（internal/launch/ 以下）。
package main

import (
	"fmt"
	"os"

	"github.com/tana9/yazipane/internal/commands"
	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
	"github.com/tana9/yazipane/internal/launch"
)

// version は --debug 時のログに残すバージョン文字列。
const version = "0.2.0"

// pluginCommands は yazi のプラグイン（main.lua）から呼ばれるサブコマンド。
// 結果は標準出力、エラーは標準エラー出力と終了コードで返す。
var pluginCommands = map[string]func([]string) int{
	"--context-menu":  commands.ContextMenu,
	"--clipboard":     commands.ClipboardCopy,
	"--clipboard-cut": commands.ClipboardCut,
	"--drag":          commands.Drag,
	"--transfer":      commands.Transfer,
	"--paste":         commands.Paste,
	"--drives":        commands.List,
	"--free":          commands.Free,
	"--shares":        commands.Shares,
	"--network":       commands.Network,
	"--new-window":    commands.NewWindow,
	"--restart":       commands.Restart,
	"--pairs":         commands.FolderPairs,
	"--same-dir":      commands.SameDir,
	"--decode":        commands.Decode,
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) >= 1 {
		if command, ok := pluginCommands[args[0]]; ok {
			return runPluginCommand(args[0], command, args[1:])
		}
	}

	var err error
	switch {
	case len(args) >= 1 && args[0] == "--register":
		err = commands.Register()
	case len(args) >= 1 && args[0] == "--unregister":
		err = commands.Unregister()
	default:
		err = launch.Run(args, assetsFS, version)
	}
	if err == nil {
		return 0
	}
	if userErr, ok := err.(*common.UserFacingError); ok {
		interop.ShowError(userErr.Message)
	} else {
		interop.ShowError(fmt.Sprintf("予期しないエラーが発生しました。\n\n%v", err))
	}
	return 1
}

// runPluginCommand はログ有効化と、想定外の panic の捕捉を行う。
func runPluginCommand(name string, command func([]string) int, args []string) (code int) {
	logDir := os.Getenv("YAZIPANE_LOG_DIR")
	if os.Getenv("YAZIPANE_DEBUG") == "1" && logDir != "" {
		common.Enable(logDir, trimLeadingDashes(name))
		common.Write(fmt.Sprintf("args=%v", args))
	}
	defer func() {
		if r := recover(); r != nil {
			// 想定外の panic でもスタックトレースではなくメッセージだけを yazi に返す
			common.Write(fmt.Sprintf("unhandled: %v", r))
			fmt.Fprint(os.Stderr, fmt.Sprint(r))
			code = 1
		}
	}()
	args, err := commands.ExpandStdinPaths(args, os.Stdin)
	if err != nil {
		fmt.Fprint(os.Stderr, err.Error())
		return 1
	}
	return command(args)
}

func trimLeadingDashes(s string) string {
	i := 0
	for i < len(s) && s[i] == '-' {
		i++
	}
	return s[i:]
}
