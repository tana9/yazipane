package launch

import (
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/tana9/yazipane/internal/common"
)

// 普段の yazi 設定を土台に、yazipane 用の設定を重ねた設定ディレクトリを組み立てる。

// ユーザーの yazi 設定をそのままコピーするファイル/ディレクトリ
var (
	passthroughFiles = []string{"vfs.toml", "package.toml"}
	passthroughDirs  = []string{"flavors"}

	ownPlugins = []string{"yazipane.yazi", "yazipane-picker.yazi", "yazipane-pairs.yazi", "yazipane-report.yazi", "yazipane-text.yazi"}
)

const generatedHeader = "# yazipane が生成したファイル（普段の設定 + yazipane 用設定）。編集しても次回起動時に上書きされる。\n"

// UserConfigDir は普段使っている yazi の設定ディレクトリを返す。
// yazipane のペイン内から起動された場合に自分の生成ディレクトリを拾わないよう、
// YAZIPANE_USER_CONFIG_HOME を優先し、生成先と同じなら無視する。
func UserConfigDir(generated string) string {
	appData, _ := os.UserConfigDir() // Windows では %APPDATA%
	return userConfigDir(generated, os.Getenv, appData)
}

// userConfigDir はテスト用: 環境変数と %APPDATA% を引数で受け取る。
func userConfigDir(generated string, getEnv func(string) string, appData string) string {
	for _, key := range []string{"YAZIPANE_USER_CONFIG_HOME", "YAZI_CONFIG_HOME"} {
		d := getEnv(key)
		if d != "" && !common.SameDir(d, generated) {
			return d
		}
	}
	return filepath.Join(appData, "yazi", "config")
}

// NativeRatio は普段の yazi.toml の [mgr] ratio を "1,3,4" の形で返す（1 画面表示に戻すときに使う）。
// 設定が無い・読めない場合は yazi の既定値。
func NativeRatio(user string) string {
	const fallback = "1,4,3"
	data, err := os.ReadFile(filepath.Join(user, "yazi.toml"))
	if err != nil {
		return fallback
	}
	var table map[string]any
	if err := toml.Unmarshal(data, &table); err != nil {
		return fallback
	}
	mgr, ok := table["mgr"].(map[string]any)
	if !ok {
		return fallback
	}
	ratio, ok := mgr["ratio"].([]any)
	if !ok || len(ratio) != 3 {
		return fallback
	}
	parts := make([]string, 3)
	for i, v := range ratio {
		n, ok := tomlToInt64(v)
		if !ok {
			return fallback
		}
		parts[i] = strconv.FormatInt(n, 10)
	}
	return strings.Join(parts, ",")
}

func tomlToInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		if n > float64(math.MaxInt64) || n < float64(math.MinInt64) {
			return 0, false
		}
		return int64(n), true
	default:
		return 0, false
	}
}

// Build は設定を組み立てる。ユーザー設定の問題（読めない TOML など）は *warnings に追加して続行する。
func Build(dst, user string, assets fs.FS, warnings *[]string) error {
	if err := os.MkdirAll(dst, 0o777); err != nil {
		return err
	}
	if err := buildPlugins(dst, user, assets, warnings); err != nil {
		return err
	}
	if err := syncPassthroughDirs(dst, user, warnings); err != nil {
		return err
	}
	if err := syncPassthroughFiles(dst, user); err != nil {
		return err
	}
	if err := buildInitLua(dst, user, assets); err != nil {
		return err
	}
	return mergeTomlFiles(dst, user, assets, warnings)
}

// syncUserDir は普段の設定のフォルダをコピーする。中にリンク先の無いリンクがあれば、それだけを除いて警告する
// （1 つのために yazipane を起動できなくならないよう）。
func syncUserDir(src, dst string, warnings *[]string) error {
	broken, err := common.SyncDir(src, dst)
	if err != nil {
		return err
	}
	if len(broken) > 0 {
		*warnings = append(*warnings, fmt.Sprintf("リンク先が無い項目 %d 件を除いて読み込みました: %s", len(broken), strings.Join(broken, "、")))
	}
	return nil
}

// syncPassthroughDirs はユーザー設定の flavors 等のフォルダをそのままコピーする（無ければ生成先からも消す）。
func syncPassthroughDirs(dst, user string, warnings *[]string) error {
	for _, name := range passthroughDirs {
		src := filepath.Join(user, name)
		outDir := filepath.Join(dst, name)
		info, err := os.Stat(src)
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("フォルダではありません: %s", src)
			}
			if err := syncUserDir(src, outDir, warnings); err != nil {
				return err
			}
		} else {
			if !missingPath(src, err) {
				return err
			}
			if err := os.RemoveAll(outDir); err != nil {
				return err
			}
		}
	}
	return nil
}

// syncPassthroughFiles はユーザー設定の vfs.toml 等をそのままコピーする（無ければ生成先からも消す）。
func syncPassthroughFiles(dst, user string) error {
	for _, name := range passthroughFiles {
		src := filepath.Join(user, name)
		outFile := filepath.Join(dst, name)
		if data, err := os.ReadFile(src); err == nil {
			if err := common.WriteIfChanged(outFile, data); err != nil {
				return err
			}
		} else {
			if !missingPath(src, err) {
				return err
			}
			if err := os.Remove(outFile); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

// missingPath はリンク先だけが無い場合を除き、パス自体が存在しないかを返す。
func missingPath(path string, err error) bool {
	if !os.IsNotExist(err) {
		return false
	}
	_, err = os.Lstat(path)
	return os.IsNotExist(err)
}

// buildInitLua は yazipane の初期化を先に行い、その後にユーザーの init.lua を続けたものを書き出す。
func buildInitLua(dst, user string, assets fs.FS) error {
	initData, err := common.Read(assets, "assets/yazi/init.lua")
	if err != nil {
		return err
	}
	init := string(initData)
	userInit := filepath.Join(user, "init.lua")
	if data, err := os.ReadFile(userInit); err == nil {
		init += fmt.Sprintf("\n-- ===== %s =====\n", userInit)
		init += string(data)
	} else if !missingPath(userInit, err) {
		return err
	}
	return common.WriteIfChanged(filepath.Join(dst, "init.lua"), []byte(init))
}

// mergeTomlFiles はユーザーの yazi.toml / keymap.toml / theme.toml に yazipane 用の設定を重ねて書き出す。
func mergeTomlFiles(dst, user string, assets fs.FS, warnings *[]string) error {
	for _, name := range []string{"yazi.toml", "keymap.toml", "theme.toml"} {
		overlayData, err := common.Read(assets, "assets/yazi/"+name)
		if err != nil {
			return err
		}
		userFile := filepath.Join(user, name)
		baseText := ""
		if data, err := os.ReadFile(userFile); err == nil {
			baseText = string(data)
		} else if !os.IsNotExist(err) {
			*warnings = append(*warnings, fmt.Sprintf("%s を読み込めないため、yazipane の設定だけを使います。ファイルとアクセス権を確認して再起動してください: %s", userFile, err.Error()))
		}
		merged, reason, err := MergeToml(baseText, string(overlayData))
		if err != nil {
			return err
		}
		if reason != "" {
			*warnings = append(*warnings, fmt.Sprintf("%s を読み込めないため、yazipane の設定だけを使います。内容を確認して再起動してください: %s", userFile, reason))
		}
		if name == "yazi.toml" {
			merged, err = addPreviewDefaults(merged, filepath.Dir(dst))
			if err != nil {
				return err
			}
			merged, err = addTextPreviewers(merged)
			if err != nil {
				return err
			}
		}
		if err := common.WriteIfChanged(filepath.Join(dst, name), []byte(merged)); err != nil {
			return err
		}
	}
	return nil
}

// yazi の画像キャッシュは解像度をキーに含まないため、上限ごとに保存先を分ける。
func addPreviewDefaults(merged, baseDir string) (string, error) {
	var config map[string]any
	if err := toml.Unmarshal([]byte(merged), &config); err != nil {
		return "", err
	}
	preview, ok := config["preview"].(map[string]any)
	if !ok {
		if _, exists := config["preview"]; exists {
			return merged, nil
		}
		preview = map[string]any{}
		config["preview"] = preview
	}
	if _, ok := preview["max_width"]; !ok {
		preview["max_width"] = int64(3840)
	}
	if _, ok := preview["max_height"]; !ok {
		preview["max_height"] = int64(2160)
	}
	width, widthOK := tomlToInt64(preview["max_width"])
	height, heightOK := tomlToInt64(preview["max_height"])
	if _, ok := preview["cache_dir"]; !ok && widthOK && heightOK && width > 0 && height > 0 {
		preview["cache_dir"] = filepath.Join(baseDir, "preview-cache", fmt.Sprintf("%dx%d", width, height))
	}
	var buf strings.Builder
	buf.WriteString(generatedHeader)
	if err := toml.NewEncoder(&buf).Encode(config); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// addTextPreviewers は、yazi が既定で code を使う種類のプレビューを、Shift_JIS なども読める yazipane-text に割り当てる。
// 普段の設定のプレビュー（Markdown を glow で表示するなど）を優先するため、prepend_previewers の末尾に足し、
// 一覧全体（previewers）を自分で決めている場合は何もしない。
func addTextPreviewers(merged string) (string, error) {
	var config map[string]any
	if err := toml.Unmarshal([]byte(merged), &config); err != nil {
		return "", err
	}
	plugin, ok := config["plugin"].(map[string]any)
	if !ok {
		if _, exists := config["plugin"]; exists {
			return merged, nil
		}
		plugin = map[string]any{}
		config["plugin"] = plugin
	}
	if _, exists := plugin["previewers"]; exists {
		return merged, nil
	}
	rules, ok := plugin["prepend_previewers"].([]any)
	if _, exists := plugin["prepend_previewers"]; exists && !ok {
		return merged, nil
	}
	for _, mime := range []string{"text/*", "application/{mbox,javascript,wine-extension-ini}"} {
		rules = append(rules, map[string]any{"mime": mime, "run": "yazipane-text"})
	}
	plugin["prepend_previewers"] = rules

	var buf strings.Builder
	buf.WriteString(generatedHeader)
	if err := toml.NewEncoder(&buf).Encode(config); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// buildPlugins はユーザーのプラグイン + yazipane.yazi を dst/plugins に揃える。
func buildPlugins(dst, user string, assets fs.FS, warnings *[]string) error {
	plugins := filepath.Join(dst, "plugins")
	keep := make(map[string]struct{}, len(ownPlugins))
	for _, p := range ownPlugins {
		keep[strings.ToLower(p)] = struct{}{}
	}

	userPlugins := filepath.Join(user, "plugins")
	if err := copyUserPlugins(userPlugins, plugins, keep, warnings); err != nil {
		return err
	}
	if err := common.Extract(assets, "assets/yazi/plugins", plugins); err != nil {
		return err
	}
	return removeUnusedPlugins(plugins, keep)
}

func copyUserPlugins(userPlugins, plugins string, keep map[string]struct{}, warnings *[]string) error {
	entries, err := os.ReadDir(userPlugins)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		if _, statErr := os.Lstat(userPlugins); statErr == nil || !os.IsNotExist(statErr) {
			return err
		}
	}
	if err == nil {
		for _, e := range entries {
			if slices.ContainsFunc(ownPlugins, func(p string) bool { return strings.EqualFold(p, e.Name()) }) {
				continue
			}
			src := filepath.Join(userPlugins, e.Name())
			info, err := os.Stat(src)
			if err != nil {
				if common.IsBrokenLink(src, err) {
					continue
				}
				return err
			}
			if !info.IsDir() {
				continue
			}
			keep[strings.ToLower(e.Name())] = struct{}{}
			if err := syncUserDir(src, filepath.Join(plugins, e.Name()), warnings); err != nil {
				return err
			}
		}
	}
	return nil
}

func removeUnusedPlugins(plugins string, keep map[string]struct{}) error {
	// ユーザー側で削除されたプラグインを消す。
	entries, err := os.ReadDir(plugins)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if _, ok := keep[strings.ToLower(e.Name())]; ok {
			continue
		}
		path := filepath.Join(plugins, e.Name())
		if e.IsDir() {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		} else if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

// MergeToml は baseText に overlay を重ねる。baseText が空か壊れている場合は overlay だけを使い、
// 壊れていた場合はその理由を reason に返す（続行する。致命的エラーは err）。
func MergeToml(baseText, overlayText string) (merged string, reason string, err error) {
	var overlay map[string]any
	if err := toml.Unmarshal([]byte(overlayText), &overlay); err != nil {
		return "", "", err
	}

	base := map[string]any{}
	if strings.TrimSpace(baseText) != "" {
		if err := toml.Unmarshal([]byte(baseText), &base); err != nil {
			// ユーザー設定が壊れている場合は yazipane の設定だけで起動する
			reason = err.Error()
			base = map[string]any{}
		}
	}

	mergeTomlTables(base, overlay)

	var buf strings.Builder
	buf.WriteString(generatedHeader)
	if err := toml.NewEncoder(&buf).Encode(base); err != nil {
		return "", reason, err
	}
	return buf.String(), reason, nil
}

// mergeTomlTables は target に overlay を再帰的に重ねる。prepend_* の配列は overlay を先頭に、
// append_* の配列は overlay を末尾に連結し、それ以外の値は overlay で上書きする。
func mergeTomlTables(target, overlay map[string]any) {
	for key, ov := range overlay {
		bv := target[key]

		if ot, ok := ov.(map[string]any); ok {
			if bt, ok := bv.(map[string]any); ok {
				mergeTomlTables(bt, ot)
				continue
			}
		}

		if oList, ok := ov.([]any); ok {
			if bList, ok := bv.([]any); ok {
				switch {
				case strings.HasPrefix(key, "prepend_"):
					target[key] = slices.Concat(oList, bList)
					continue
				case strings.HasPrefix(key, "append_"):
					target[key] = slices.Concat(bList, oList)
					continue
				}
			}
		}

		target[key] = ov
	}
}
