// Package launch はランチャー（WezTerm の起動・設定の合成・ウィンドウの状態）。
package launch

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

var (
	user32  = interop.User32
	shell32 = interop.Shell32
)

// Instances は起動中の yazipane の記録（%LOCALAPPDATA%\yazipane\instances\<ランチャーのPID>.txt）。
// --reuse で起動したときに、既に開いているウィンドウへ移動先を伝えるのに使う。
// 中身は 3 行: 左の yazi のクライアント ID / 右の yazi のクライアント ID / WezTerm の PID。

// InstanceEntry は一つの記録。
type InstanceEntry struct {
	File       string
	LeftID     uint64
	RightID    uint64
	WeztermPID int
}

// Instances は stateDir 配下の記録を管理する。
type Instances struct {
	dir string
}

// NewInstances は stateDir 配下の instances フォルダを対象にする。
func NewInstances(stateDir string) *Instances {
	return &Instances{dir: filepath.Join(stateDir, "instances")}
}

// Add は起動した WezTerm を記録する。戻り値は終了時に消すファイル。
func (i *Instances) Add(leftID, rightID uint64, weztermPID int) (string, error) {
	if err := os.MkdirAll(i.dir, 0o777); err != nil {
		return "", err
	}
	file := filepath.Join(i.dir, fmt.Sprintf("%d.txt", os.Getpid()))
	content := fmt.Sprintf("%d\n%d\n%d\n", leftID, rightID, weztermPID)
	if err := publishInstance(file, content); err != nil {
		return "", err
	}
	return file, nil
}

// publishInstance は完成した記録をリネームで公開する。
func publishInstance(file, content string) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), "instance-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		return err
	}
	return nil
}

// RemoveInstance は記録ファイルを消す。無ければ何もしない。
func RemoveInstance(file string) {
	_ = os.Remove(file)
}

// Alive はまだ動いている yazipane を新しい順に返す。終了済みの記録は消す。
func (i *Instances) Alive() []InstanceEntry {
	entries, err := os.ReadDir(i.dir)
	if err != nil {
		return nil
	}
	type withTime struct {
		entry InstanceEntry
		t     time.Time
	}
	var list []withTime
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		file := filepath.Join(i.dir, e.Name())
		entry, ok := ParseInstance(file)
		if ok && isWezterm(entry.WeztermPID) {
			t := time.Time{}
			if info, err := e.Info(); err == nil {
				t = info.ModTime()
			}
			list = append(list, withTime{entry, t})
		} else {
			RemoveInstance(file)
		}
	}
	slices.SortFunc(list, func(a, b withTime) int { return b.t.Compare(a.t) })
	result := make([]InstanceEntry, len(list))
	for idx, x := range list {
		result[idx] = x.entry
	}
	return result
}

// ParseInstance は記録ファイルを読む。壊れていれば ok=false。
func ParseInstance(file string) (InstanceEntry, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return InstanceEntry{}, false
	}
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	for idx := range lines {
		lines[idx] = strings.TrimSuffix(lines[idx], "\r")
	}
	if len(lines) < 3 {
		return InstanceEntry{}, false
	}
	l, err1 := strconv.ParseUint(lines[0], 10, 64)
	r, err2 := strconv.ParseUint(lines[1], 10, 64)
	pid, err3 := strconv.Atoi(lines[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return InstanceEntry{}, false
	}
	return InstanceEntry{file, l, r, pid}, true
}

// WindowReady は、PID が launcherPID の yazipane が WezTerm のウィンドウを出しているか。
func WindowReady(stateDir string, launcherPID int) bool {
	entry, ok := ParseInstance(filepath.Join(NewInstances(stateDir).dir, fmt.Sprintf("%d.txt", launcherPID)))
	return ok && isWezterm(entry.WeztermPID) && mainWindowHandle(entry.WeztermPID) != 0
}

func isWezterm(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)

	const stillActive = 259
	var exitCode uint32
	if err := windows.GetExitCodeProcess(h, &exitCode); err != nil || exitCode != stillActive {
		return false
	}

	path, ok := processImagePath(h)
	if !ok {
		// 動いているのに名前を確かめられない場合は、記録を消さないよう生きているものとして扱う
		return true
	}
	return isWeztermImage(path)
}

// processImagePath はプロセスの実行ファイルのフルパス。MAX_PATH を超えるパスでも読めるよう、
// Windows の長いパスの上限（32767 文字）までバッファを広げて試す。
func processImagePath(h windows.Handle) (string, bool) {
	for n := uint32(windows.MAX_PATH); ; n *= 4 {
		buf := make([]uint16, n)
		size := n
		err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size)
		if err == nil {
			return windows.UTF16ToString(buf[:size]), true
		}
		if err != windows.ERROR_INSUFFICIENT_BUFFER || n >= 32768 {
			return "", false
		}
	}
}

func isWeztermImage(path string) bool {
	name := filepath.Base(path)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	return strings.EqualFold(name, "wezterm-gui")
}

// Reuse は起動中のウィンドウで左右のフォルダを開き直し、そのウィンドウを前面に出す。
// left / right が空文字ならフォルダは変えない。ya が無ければ false。
// 左右どちらかの cd が失敗しても（結果とログは emitCd が個別に出す）、ウィンドウが見つかる限りはそれを
// 前面に出して true を返す。ここで false にして呼び出し側に新しいウィンドウを起動させると、
// 既にどちらかのペインだけ移動済みの状態と合わせて 2 つの食い違うウィンドウになってしまうため。
func Reuse(entry InstanceEntry, ya, left, right string) bool {
	return reuse(entry, ya, left, right, emitCd, mainWindowHandle, isIconic, func(hwnd uintptr) { showWindow(hwnd, swRestore) }, func(hwnd uintptr) { interop.SetForegroundWindow(hwnd) })
}

func reuse(entry InstanceEntry, ya, left, right string, emit func(string, uint64, string) bool, find func(int) uintptr, iconic func(uintptr) bool, restore, focus func(uintptr)) bool {
	if (left != "" || right != "") && ya == "" {
		return false
	}
	if left != "" {
		emit(ya, entry.LeftID, left)
	}
	if right != "" {
		emit(ya, entry.RightID, right)
	}

	hwnd := find(entry.WeztermPID)
	if hwnd == 0 {
		return false
	}
	if iconic(hwnd) {
		restore(hwnd)
	}
	focus(hwnd)
	return true
}

func emitCd(ya string, id uint64, dir string) bool {
	cmd := exec.Command(ya, "emit-to", strconv.FormatUint(id, 10), "cd", dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		code = -1
	}
	common.Write(fmt.Sprintf("reuse: ya emit-to %d cd %s -> %d %s", id, dir, code, strings.TrimSpace(stderr.String())))
	return code == 0
}

const (
	swRestore = 9
	gwOwner   = 4
)

var (
	procIsIconic   = user32.NewProc("IsIconic")
	procShowWindow = user32.NewProc("ShowWindow")
	procGetWindow  = user32.NewProc("GetWindow")
)

func isIconic(hwnd uintptr) bool {
	r, _, _ := procIsIconic.Call(hwnd)
	return r != 0
}

func showWindow(hwnd uintptr, cmd int) {
	procShowWindow.Call(hwnd, uintptr(cmd))
}

// mainWindowHandle は .NET の Process.MainWindowHandle 相当（オーナーの無い、見える最初の
// トップレベルウィンドウ）を探す。
func mainWindowHandle(pid int) uintptr {
	var found uintptr
	targetPID := uint32(pid)
	cb := windows.NewCallback(func(hwnd, _ uintptr) uintptr {
		_, p := interop.GetWindowThreadProcessId(hwnd)
		if p != targetPID || !interop.IsWindowVisible(hwnd) {
			return 1
		}
		if owner, _, _ := procGetWindow.Call(hwnd, gwOwner); owner != 0 {
			return 1
		}
		found = hwnd
		return 0
	})
	windows.EnumWindows(cb, nil)
	return found
}
