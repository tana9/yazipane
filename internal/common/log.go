package common

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"time"
)

var logPath string

// Enable はデバッグ時のみ、起動セッションとプロセスごとに別ファイルへ記録する。
func Enable(directory, name string) {
	if err := os.MkdirAll(directory, 0o777); err != nil {
		logPath = ""
		return
	}
	logPath = filepath.Join(directory, fmt.Sprintf("%s-%d.log", name, os.Getpid()))
}

// Prune は root 直下の起動ごとのログフォルダを新しい順に keep 件だけ残し、古いものを消す。
// 使用中（別の yazipane が書き込み中）などで消せないものは残す。
func Prune(root string, keep int) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	type dirInfo struct {
		path    string
		created time.Time
	}
	var dirs []dirInfo
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		dirs = append(dirs, dirInfo{filepath.Join(root, e.Name()), creationTime(info)})
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].created.After(dirs[j].created) })
	if len(dirs) <= keep {
		return
	}
	for _, d := range dirs[keep:] {
		_ = os.RemoveAll(d.path)
	}
}

// creationTime は Windows のファイル作成日時を返す（取れなければ更新日時）。
func creationTime(info os.FileInfo) time.Time {
	if sys, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, sys.CreationTime.Nanoseconds())
	}
	return info.ModTime()
}

// Write はログを1行追記する。失敗はアプリ本体の操作を失敗させない。
func Write(message string) {
	if logPath == "" {
		return
	}
	line := fmt.Sprintf("%s %s\n", time.Now().Format("2006-01-02 15:04:05.000"), message)
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}
