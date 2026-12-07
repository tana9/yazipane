package launch

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tana9/yazipane/internal/common"
)

// ランチャー: 埋め込んだ WezTerm 設定と、普段の yazi 設定に yazipane 用の設定を重ねたものを
// %LOCALAPPDATA%\yazipane に書き出し、専用設定で WezTerm を新しいプロセスとして起動して、終了まで待つ。

// --debug のログを残す起動回数
const keepLogSessions = 20

type launcherOptions struct {
	Debug bool
	Reuse bool
	Dirs  []string
}

func parseOptions(rawArgs []string) launcherOptions {
	var opts launcherOptions
	for _, a := range rawArgs {
		switch a {
		case "--debug":
			opts.Debug = true
		case "--reuse":
			opts.Reuse = true
		default:
			opts.Dirs = append(opts.Dirs, restoreTrailingBackslash(a))
		}
	}
	return opts
}

// restoreTrailingBackslash は、エクスプローラーの右クリック（"%V"）から "C:\" が渡されたときに、
// Windows の引数の規則で末尾の \" が引用符として読まれて C:" になったものを C:\ に戻す。
// フォルダ名に " は使えないので、末尾の " は必ずこの形から来ている。
func restoreTrailingBackslash(arg string) string {
	if before, ok := strings.CutSuffix(arg, `"`); ok {
		return before + `\`
	}
	return arg
}

// Run はランチャーの本体。assets は exe に埋め込んだ assets/ 以下。version はログに残すバージョン文字列。
func Run(rawArgs []string, assets fs.FS, version string) error {
	opts := parseOptions(rawArgs)

	baseDir := dataDir(os.Getenv("LOCALAPPDATA"), os.Getenv("YAZIPANE_TEST_SESSION"))
	if err := os.MkdirAll(baseDir, 0o777); err != nil {
		return err
	}
	logDir := ""
	if opts.Debug {
		logDir = startDebugLog(baseDir)
	}
	common.Write(fmt.Sprintf("yazipane %s args=%v", version, rawArgs))

	instances := NewInstances(baseDir)
	if opts.Reuse {
		ok, err := tryReuse(instances, opts.Dirs)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
	}

	yaziDir := filepath.Join(baseDir, "yazi")
	userYazi := UserConfigDir(yaziDir)
	common.Write("user yazi config: " + userYazi)
	warnings, err := generateConfig(baseDir, yaziDir, userYazi, assets)
	if err != nil {
		return err
	}

	wezterm := findExe("wezterm-gui")
	if wezterm == "" {
		return common.Errorf("wezterm-gui.exe が見つかりません。\n\nscoop install wezterm\nまたは\nwinget install wez.wezterm\nでインストールしてください。")
	}
	yazi := findExe("yazi")
	if yazi == "" {
		return common.Errorf("yazi.exe が見つかりません。\n\nscoop install yazi\nまたは\nwinget install sxyazi.yazi\nでインストールしてください。")
	}

	left, right, err := ResolveDirs(opts.Dirs, baseDir)
	if err != nil {
		return err
	}

	// yazi の DDS クライアント ID。複数の yazipane を同時に起動しても衝突しないよう起動ごとに変える。
	// Lua の数値で正確に扱えるよう 2^52 未満にしておく。
	id := uint64(time.Now().UnixNano())%(1<<52) + 1
	// 前回のウィンドウの位置があれば、WezTerm 側では最大化せずにこちらで復元する
	restore, hasRestore := LoadPlacement(baseDir)

	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	cmd := exec.Command(wezterm, "--config-file", filepath.Join(baseDir, "wezterm.lua"), "start", "--always-new-process")
	cmd.Dir = left
	if session := os.Getenv("YAZIPANE_UI_TEST_SESSION"); isGUIDN(session) {
		cmd.Args = append(cmd.Args, "--class", "yazipane-test-"+strings.ToLower(session))
	}
	cmd.Env = buildEnvironment(os.Environ(), envVars{
		BaseDir: baseDir, YaziDir: yaziDir, UserYazi: userYazi, Yazi: yazi, Exe: exe,
		Left: left, Right: right, ID: id, Warnings: warnings, RestoreWindow: hasRestore, LogDir: logDir,
	})
	logEnvironment(cmd.Env)
	common.Write(fmt.Sprintf("start: %s %s", wezterm, strings.Join(cmd.Args[1:], " ")))

	return startAndWait(cmd, instances, id, baseDir, restore, hasRestore)
}

func dataDir(local, testSession string) string {
	root := filepath.Join(local, "yazipane")
	if isGUIDN(testSession) {
		return filepath.Join(root, "smoke", strings.ToLower(testSession))
	}
	return root
}

// isGUIDN は .NET の Guid.TryParseExact(s, "N", ...) 相当（32 桁の 16 進数）。
func isGUIDN(s string) bool {
	if len(s) != 32 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// startDebugLog は起動ごとのログフォルダを作って記録を始める。起動ごとにフォルダが増えるので、古いものは消す。
func startDebugLog(baseDir string) string {
	logsRoot := filepath.Join(baseDir, "logs")
	common.Prune(logsRoot, keepLogSessions-1)
	logDir := filepath.Join(logsRoot, fmt.Sprintf("%s-%d-%s", time.Now().Format("20060102-150405"), os.Getpid(), randomHexID()))
	common.Enable(logDir, "launcher")
	return logDir
}

func randomHexID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}

// tryReuse は --reuse: 起動中の yazipane があれば、新しいウィンドウを開かずにそのウィンドウでフォルダを開く。
func tryReuse(instances *Instances, dirs []string) (bool, error) {
	alive := instances.Alive()
	if len(alive) == 0 {
		return false, nil
	}
	running := alive[0]
	var l, r string
	if len(dirs) >= 1 {
		var err error
		l, err = CheckDir(dirs[0])
		if err != nil {
			return false, err
		}
		if len(dirs) >= 2 {
			r, err = CheckDir(dirs[1])
			if err != nil {
				return false, err
			}
		} else {
			r = l
		}
	}
	if Reuse(running, findExe("ya"), l, r) {
		common.Write(fmt.Sprintf("reuse: wezterm pid=%d", running.WeztermPID))
		return true, nil
	}
	common.Write("reuse: 起動中のウィンドウに伝えられないので、新しく起動する")
	return false, nil
}

// generateConfig は WezTerm / yazi の設定を書き出す。普段の設定の問題（読めない TOML など）は警告として返す。
// 複数の yazipane を同時に起動したときに設定ファイルを同時に書き換えないよう、生成中は排他する。
func generateConfig(baseDir, yaziDir, userYazi string, assets fs.FS) ([]string, error) {
	var warnings []string
	timeoutErr := common.Errorf("設定の生成を待ちきれませんでした。別の yazipane の起動が終わってから再試行してください。")
	err := common.WithNamedMutex(`Local\yazipane-config`, 10*time.Second, timeoutErr, func() error {
		weztermLua, err := common.Read(assets, "assets/wezterm.lua")
		if err != nil {
			return err
		}
		if err := Build(yaziDir, userYazi, assets, &warnings); err != nil {
			return common.Errorf("設定の生成に失敗しました:\n%s", err.Error())
		}
		if err := common.WriteIfChanged(filepath.Join(baseDir, "wezterm.lua"), weztermLua); err != nil {
			return common.Errorf("設定の生成に失敗しました:\n%s", err.Error())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, w := range warnings {
		common.Write("warning: " + w)
	}
	return warnings, nil
}

type envVars struct {
	BaseDir, YaziDir, UserYazi, Yazi, Exe string
	Left, Right                           string
	ID                                    uint64
	Warnings                              []string
	RestoreWindow                         bool
	LogDir                                string
}

// buildEnvironment は WezTerm（とその中の yazi）に渡す環境変数。wezterm.lua の pane_env が yazi へ渡し直す。
// 新しい変数を足すときは pane_env にも足す。base は引き継ぐ環境変数（通常は os.Environ()）。
func buildEnvironment(base []string, e envVars) []string {
	env := make([]string, 0, len(base)+16)
	for _, kv := range base {
		if strings.HasPrefix(kv, "YAZIPANE_LOG_DIR=") || strings.HasPrefix(kv, "YAZIPANE_DEBUG=") {
			continue
		}
		env = append(env, kv)
	}

	set := func(key, value string) {
		env = append(env, key+"="+value)
	}
	// WezTerm (Windows) は起動時にレジストリのユーザー環境変数で自身の環境を上書きするため、
	// YAZI_CONFIG_HOME を直接渡すとユーザー設定値に戻されてしまう。別名で渡して Lua 側で詰め替える。
	set("YAZIPANE_CONFIG_HOME", e.YaziDir)
	// ペイン内から yazipane を再度起動したときに、普段の設定の場所が分かるようにする
	set("YAZIPANE_USER_CONFIG_HOME", e.UserYazi)
	set("YAZIPANE_YAZI", e.Yazi)
	// 普段の WezTerm 設定（フォントや配色など）を土台にするため、その場所を渡す
	userWezterm := UserWeztermConfig(filepath.Join(e.BaseDir, "wezterm.lua"))
	set("YAZIPANE_USER_WEZTERM", userWezterm)
	// WezTerm から yazi へ 1 画面 / 2 画面の切り替えを伝えるのに使う（無ければその機能だけ無効）
	set("YAZIPANE_YA", findExe("ya"))
	// 1 画面のときに使う、普段の yazi の列の比率
	set("YAZIPANE_NATIVE_RATIO", NativeRatio(e.UserYazi))
	// 右クリックメニューなどのために yazi のプラグインから自分自身を呼ぶ
	set("YAZIPANE_EXE", e.Exe)
	set("YAZIPANE_LEFT_DIR", e.Left)
	set("YAZIPANE_RIGHT_DIR", e.Right)
	set("YAZIPANE_LEFT_ID", strconv.FormatUint(e.ID, 10))
	set("YAZIPANE_RIGHT_ID", strconv.FormatUint(e.ID+1, 10))
	// 前回のフォルダを記録する場所
	set("YAZIPANE_STATE_DIR", e.BaseDir)
	// 設定の生成中に見つかった問題を yazi の通知で表示する
	set("YAZIPANE_WARNINGS", strings.Join(e.Warnings, "\n"))
	restoreFlag := ""
	if e.RestoreWindow {
		restoreFlag = "1"
	}
	set("YAZIPANE_RESTORE_WINDOW", restoreFlag)
	if e.LogDir != "" {
		set("YAZI_LOG", "debug")
		set("YAZIPANE_DEBUG", "1")
		set("YAZIPANE_LOG_DIR", e.LogDir)
	}
	return env
}

// logEnvironment は起動に使う主要な環境変数を --debug のログに残す。
func logEnvironment(env []string) {
	for _, key := range []string{"YAZIPANE_YAZI", "YAZIPANE_YA", "YAZIPANE_USER_WEZTERM", "YAZIPANE_NATIVE_RATIO",
		"YAZIPANE_LEFT_DIR", "YAZIPANE_RIGHT_DIR", "YAZIPANE_LEFT_ID", "YAZIPANE_RIGHT_ID"} {
		common.Write(fmt.Sprintf("%s=%s", key, envValue(env, key)))
	}
}

func envValue(env []string, key string) string {
	prefix := key + "="
	for i := len(env) - 1; i >= 0; i-- {
		if strings.HasPrefix(env[i], prefix) {
			return env[i][len(prefix):]
		}
	}
	return ""
}

// startAndWait は WezTerm を起動し、ウィンドウに yazipane のアイコンを付けて、WezTerm が終了するまで待つ。
func startAndWait(cmd *exec.Cmd, instances *Instances, id uint64, baseDir string, restore SavedPlacement, hasRestore bool) error {
	if err := cmd.Start(); err != nil {
		common.Write("start failed: " + err.Error())
		return common.Errorf("WezTerm の起動に失敗しました:\n%s", err.Error())
	}

	record, err := instances.Add(id, id+1, cmd.Process.Pid)
	if err != nil {
		// 記録できないまま起動したウィンドウを残すと、次回 --reuse でも見つけられない孤立プロセスになる
		common.Write("instances.Add failed, killing the started WezTerm: " + err.Error())
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		return err
	}
	defer RemoveInstance(record)
	defer os.Remove(filepath.Join(baseDir, fmt.Sprintf("pane-%d.txt", id)))
	defer os.Remove(filepath.Join(baseDir, fmt.Sprintf("pane-%d.txt", id+1)))

	ApplyIconAndWait(cmd, baseDir, restore, hasRestore)
	return nil
}

// UserWeztermConfig は普段の WezTerm 設定ファイルを探す（WezTerm と同じ優先順:
// YAZIPANE_USER_WEZTERM → WEZTERM_CONFIG_FILE → ~/.config/wezterm/wezterm.lua → ~/.wezterm.lua）。
// yazipane のペイン内から起動されたときに自分の設定を拾わないよう、own と同じなら無視する。
func UserWeztermConfig(own string) string {
	home := os.Getenv("USERPROFILE")
	return userWeztermConfig(own, os.Getenv, home)
}

// userWeztermConfig はテスト用: 環境変数とホームフォルダを引数で受け取る。
func userWeztermConfig(own string, getEnv func(string) string, home string) string {
	candidates := []string{
		getEnv("YAZIPANE_USER_WEZTERM"),
		getEnv("WEZTERM_CONFIG_FILE"),
		filepath.Join(home, ".config", "wezterm", "wezterm.lua"),
		filepath.Join(home, ".wezterm.lua"),
	}
	ownAbs, _ := filepath.Abs(own)
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if _, err := os.Stat(c); err != nil {
			continue
		}
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		if !strings.EqualFold(abs, ownAbs) {
			return abs
		}
	}
	return ""
}

// ResolveDirs は左右のディレクトリを決める。引数があればそれを使い、無ければ前回終了時のフォルダ
// （yazi のプラグインが記録したもの）を復元する。前回のフォルダが無い・消えている場合はカレントディレクトリ
// （exe の場所ならホーム）。
func ResolveDirs(dirs []string, stateDir string) (left, right string, err error) {
	if len(dirs) >= 1 {
		l, err := CheckDir(dirs[0])
		if err != nil {
			return "", "", err
		}
		if len(dirs) >= 2 {
			r, err := CheckDir(dirs[1])
			if err != nil {
				return "", "", err
			}
			return l, r, nil
		}
		return l, l, nil
	}

	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	// ダブルクリック起動などで exe の場所が cwd になっている場合はホームを使う
	if exe, err := os.Executable(); err == nil {
		if common.SameDir(filepath.Dir(exe), cwd) {
			cwd = os.Getenv("USERPROFILE")
		}
	}
	l := lastDir(stateDir, "left")
	if l == "" {
		l = cwd
	}
	r := lastDir(stateDir, "right")
	if r == "" {
		r = lastDir(stateDir, "left")
	}
	if r == "" {
		r = cwd
	}
	return l, r, nil
}

func lastDir(stateDir, side string) string {
	data, err := os.ReadFile(filepath.Join(stateDir, "last-"+side+".txt"))
	if err != nil {
		return ""
	}
	dir := strings.TrimSpace(string(data))
	if dir == "" {
		return ""
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	return abs
}

// CheckDir は p がフォルダとして開けることを確かめ、絶対パスを返す。
func CheckDir(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err == nil && !info.IsDir() {
		return "", common.Errorf("ディレクトリではありません: %s", p)
	}
	if err != nil {
		return "", common.Errorf("ディレクトリが開けません: %s", p)
	}
	return abs, nil
}

var shimPathPattern = regexp.MustCompile(`(?m)^\s*path\s*=\s*"?([^"\r\n]+?)"?\s*$`)

// findExe は PATH から実行ファイルを探す（現在の環境変数 PATH を使う）。
func findExe(name string) string {
	return FindExe(name, os.Getenv("PATH"))
}

// FindExe はテスト用: PATH を引数で受け取る。scoop の shim だった場合は実体のパスを返す
// （shim はコンソールアプリなので、GUI を shim 経由で起動すると黒い窓が出るため）。
func FindExe(name, path string) string {
	for _, dir := range strings.Split(path, string(os.PathListSeparator)) {
		dir = strings.TrimSpace(dir)
		dir = strings.Trim(dir, `"`)
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name+".exe")
		if _, err := os.Stat(candidate); err != nil {
			continue
		}
		if target := ResolveShim(candidate); target != "" {
			return target
		}
		return candidate
	}
	return ""
}

// ResolveShim は scoop の shim なら実体のパスを返す。shim でない・読めない場合は空文字
// （shim の exe をそのまま使う）。
func ResolveShim(exe string) string {
	shim := strings.TrimSuffix(exe, filepath.Ext(exe)) + ".shim"
	data, err := os.ReadFile(shim)
	if err != nil {
		return ""
	}
	m := shimPathPattern.FindStringSubmatch(string(data))
	if m == nil {
		return ""
	}
	target := strings.TrimSpace(m[1])
	if target == "" {
		return ""
	}
	if _, err := os.Stat(target); err != nil {
		return ""
	}
	return target
}
