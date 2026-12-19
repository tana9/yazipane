package launch

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	toml "github.com/pelletier/go-toml/v2"
	"golang.org/x/sys/windows"
)

func BenchmarkBuild_変更なし(b *testing.B) {
	tmp := b.TempDir()
	user, dst := filepath.Join(tmp, "user"), filepath.Join(tmp, "out")
	for i := 0; i < 500; i++ {
		path := filepath.Join(user, "plugins", fmt.Sprintf("plugin-%02d.yazi", i/25), fmt.Sprintf("file-%03d.lua", i))
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("-- plugin\n"), 0o666); err != nil {
			b.Fatal(err)
		}
	}
	assets := os.DirFS(filepath.Join("..", ".."))
	var warnings []string
	if err := Build(dst, user, assets, &warnings); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		warnings = nil
		if err := Build(dst, user, assets, &warnings); err != nil {
			b.Fatal(err)
		}
	}
}

func writeTestFile(t *testing.T, base, rel, content string) string {
	t.Helper()
	path := filepath.Join(base, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}

func parseTomlTable(t *testing.T, text string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := toml.Unmarshal([]byte(text), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func tomlKeysOf(t *testing.T, m map[string]any, table, array string) []string {
	t.Helper()
	tt, ok := m[table].(map[string]any)
	if !ok {
		t.Fatalf("table %q not found in %v", table, m)
	}
	arr, ok := tt[array].([]any)
	if !ok {
		t.Fatalf("array %q not found in %v", array, tt)
	}
	keys := make([]string, len(arr))
	for i, v := range arr {
		entry, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("entry %d is not a table: %v", i, v)
		}
		on, _ := entry["on"].(string)
		keys[i] = on
	}
	return keys
}

func TestAddPreviewDefaults_未指定の画像上限と専用キャッシュを設定する(t *testing.T) {
	dir := t.TempDir()
	got, err := addPreviewDefaults("[mgr]\nratio = [0, 3, 2]\n", dir)
	if err != nil {
		t.Fatal(err)
	}
	preview := parseTomlTable(t, got)["preview"].(map[string]any)
	if preview["max_width"] != int64(3840) || preview["max_height"] != int64(2160) ||
		preview["cache_dir"] != filepath.Join(dir, "preview-cache", "3840x2160") {
		t.Fatalf("preview = %v", preview)
	}
}

func TestAddPreviewDefaults_ユーザー設定を維持する(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name, input, cache string
	}{
		{"専用キャッシュ", "[preview]\nmax_width = 1000\n", filepath.Join(dir, "preview-cache", "1000x2160")},
		{"指定キャッシュ", "[preview]\nmax_width = 1000\ncache_dir = 'C:\\my-cache'\n", `C:\my-cache`},
		{"既定キャッシュを明示", "[preview]\nmax_width = 1000\ncache_dir = ''\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := addPreviewDefaults(tc.input, dir)
			if err != nil {
				t.Fatal(err)
			}
			preview := parseTomlTable(t, got)["preview"].(map[string]any)
			if preview["max_width"] != int64(1000) || preview["max_height"] != int64(2160) || preview["cache_dir"] != tc.cache {
				t.Fatalf("preview = %v", preview)
			}
		})
	}
}

func TestMergeToml_prepend配列はoverlayが先頭に連結される(t *testing.T) {
	user := `
[mgr]
prepend_keymap = [ { on = "<C-s>", run = "user" } ]
`
	overlay := `
[mgr]
prepend_keymap = [ { on = "<F5>", run = "ours" } ]
`
	merged, reason, err := MergeToml(user, overlay)
	if err != nil {
		t.Fatal(err)
	}
	if reason != "" {
		t.Fatalf("reason = %q", reason)
	}
	got := tomlKeysOf(t, parseTomlTable(t, merged), "mgr", "prepend_keymap")
	want := []string{"<F5>", "<C-s>"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestMergeToml_append配列はoverlayが末尾に連結される(t *testing.T) {
	user := `
[mgr]
append_keymap = [ { on = "a", run = "user" } ]
`
	overlay := `
[mgr]
append_keymap = [ { on = "b", run = "ours" } ]
`
	merged, _, err := MergeToml(user, overlay)
	if err != nil {
		t.Fatal(err)
	}
	got := tomlKeysOf(t, parseTomlTable(t, merged), "mgr", "append_keymap")
	want := []string{"a", "b"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestMergeToml_通常の値はoverlayで上書きされ他の値は残る(t *testing.T) {
	user := `
[mgr]
ratio = [1, 3, 4]
sort_by = "natural"
`
	overlay := `
[mgr]
ratio = [0, 3, 2]
`
	merged, _, err := MergeToml(user, overlay)
	if err != nil {
		t.Fatal(err)
	}
	m := parseTomlTable(t, merged)
	mgr := m["mgr"].(map[string]any)
	ratio := mgr["ratio"].([]any)
	if len(ratio) != 3 {
		t.Fatalf("ratio = %v", ratio)
	}
	for i, want := range []int64{0, 3, 2} {
		n, _ := tomlToInt64(ratio[i])
		if n != want {
			t.Errorf("ratio[%d] = %v, want %d", i, ratio[i], want)
		}
	}
	if mgr["sort_by"] != "natural" {
		t.Errorf("sort_by = %v", mgr["sort_by"])
	}
}

func TestMergeToml_片方にしかないテーブルもそのまま残る(t *testing.T) {
	user := `
[opener]
edit = [ { run = "nvim %s", block = true } ]
`
	overlay := `
[mgr]
ratio = [0, 3, 2]
`
	merged, _, err := MergeToml(user, overlay)
	if err != nil {
		t.Fatal(err)
	}
	m := parseTomlTable(t, merged)
	if _, ok := m["opener"]; !ok {
		t.Error("opener が無い")
	}
	if _, ok := m["mgr"]; !ok {
		t.Error("mgr が無い")
	}
}

func TestMergeToml_壊れたユーザー設定はoverlayだけを使いエラーを返す(t *testing.T) {
	overlay := `
[mgr]
ratio = [0, 3, 2]
`
	merged, reason, err := MergeToml("[mgr\nratio = ", overlay)
	if err != nil {
		t.Fatal(err)
	}
	if reason == "" {
		t.Fatal("reason が空")
	}
	m := parseTomlTable(t, merged)
	mgr := m["mgr"].(map[string]any)
	if _, ok := mgr["ratio"]; !ok {
		t.Error("ratio が無い")
	}
}

func TestMergeToml_テーブルの配列は見出し形式で書き出される(t *testing.T) {
	overlay := `
[mgr]
prepend_keymap = [ { on = "<F5>", run = "ours" } ]
`
	merged, _, err := MergeToml("", overlay)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(merged, "[[mgr.prepend_keymap]]") {
		t.Errorf("merged = %q", merged)
	}
}

func TestUserConfigDir_YAZI_CONFIG_HOMEがあればそれを使う(t *testing.T) {
	env := map[string]string{"YAZI_CONFIG_HOME": `C:\my\yazi`}
	got := userConfigDir(`C:\gen`, func(k string) string { return env[k] }, `C:\appdata`)
	if got != `C:\my\yazi` {
		t.Errorf("got %q", got)
	}
}

func TestUserConfigDir_無ければAPPDATAのyaziのconfig(t *testing.T) {
	got := userConfigDir(`C:\gen`, func(string) string { return "" }, `C:\appdata`)
	want := filepath.Join(`C:\appdata`, "yazi", "config")
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUserConfigDir_yazipaneのペインから起動されたら生成先ではなく普段の設定の場所を使う(t *testing.T) {
	env := map[string]string{
		"YAZIPANE_USER_CONFIG_HOME": `C:\my\yazi`,
		"YAZI_CONFIG_HOME":          `C:\gen\`,
	}
	got := userConfigDir(`C:\gen`, func(k string) string { return env[k] }, `C:\appdata`)
	if got != `C:\my\yazi` {
		t.Errorf("got %q", got)
	}
}

func TestUserConfigDir_生成先を指していたら使わない(t *testing.T) {
	env := map[string]string{"YAZI_CONFIG_HOME": `c:\GEN`}
	got := userConfigDir(`C:\gen`, func(k string) string { return env[k] }, `C:\appdata`)
	want := filepath.Join(`C:\appdata`, "yazi", "config")
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNativeRatio_設定ファイルのratioを返す(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "yazi.toml"), []byte("[mgr]\nratio = [1, 3, 4]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if got := NativeRatio(tmp); got != "1,3,4" {
		t.Errorf("got %q", got)
	}
}

func TestNativeRatio_読めなければyaziの既定値(t *testing.T) {
	cases := []struct {
		name    string
		content *string
	}{
		{"設定ファイルが無い", nil},
		{"壊れている", strPtr("[mgr\nratio = ")},
		{"範囲外の値", strPtr("[mgr]\nratio = [1, 3, 1e30]\n")},
		{"数が足りない", strPtr("[mgr]\nratio = [1, 3]\n")},
	}
	for _, c := range cases {
		tmp := t.TempDir()
		if c.content != nil {
			if err := os.WriteFile(filepath.Join(tmp, "yazi.toml"), []byte(*c.content), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		if got := NativeRatio(tmp); got != "1,4,3" {
			t.Errorf("%s: got %q, want 1,4,3", c.name, got)
		}
	}
}

func strPtr(s string) *string { return &s }

func TestTomlToInt64_整数と範囲内の小数だけを数にする(t *testing.T) {
	for _, c := range []struct {
		v    any
		want int64
		ok   bool
	}{
		{int64(3), 3, true},
		{7, 7, true},
		{4.0, 4, true},
		{1e30, 0, false},
		{-1e30, 0, false},
		{"3", 0, false},
		{nil, 0, false},
	} {
		got, ok := tomlToInt64(c.v)
		if got != c.want || ok != c.ok {
			t.Errorf("%v: got %d %v", c.v, got, ok)
		}
	}
}

func TestAddTextPreviewers_普段の設定の後ろに足す(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		want        []string
	}{
		{"未設定", "", []string{"yazipane-text", "yazipane-text"}},
		{"普段の設定を優先", "[plugin]\nprepend_previewers = [{ url = '*.md', run = 'glow' }]\n", []string{"glow", "yazipane-text", "yazipane-text"}},
		{"一覧全体を指定済み", "[plugin]\npreviewers = [{ url = '*', run = 'mine' }]\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := addTextPreviewers(tc.input)
			if err != nil {
				t.Fatal(err)
			}
			plugin := parseTomlTable(t, got)["plugin"].(map[string]any)
			rules, _ := plugin["prepend_previewers"].([]any)
			var runs []string
			for _, r := range rules {
				runs = append(runs, r.(map[string]any)["run"].(string))
			}
			if !slices.Equal(runs, tc.want) {
				t.Fatalf("got %v, want %v", runs, tc.want)
			}
		})
	}
}

// fakeAssets は assets/yazi/... の埋め込みファイルを模した一時フォルダを os.DirFS で返す。
func fakeAssets(t *testing.T) fs.FS {
	t.Helper()
	tmp := t.TempDir()
	files := map[string]string{
		"assets/yazi/init.lua":                              "require(\"yazipane\"):setup()",
		"assets/yazi/yazi.toml":                             "[mgr]\nratio = [0, 3, 2]\n",
		"assets/yazi/keymap.toml":                           "[mgr]\nprepend_keymap = [ { on = \"<F5>\", run = \"ours\" } ]\n",
		"assets/yazi/theme.toml":                            "[which]\ncols = 1\n",
		"assets/yazi/plugins/yazipane.yazi/main.lua":        "-- main",
		"assets/yazi/plugins/yazipane-picker.yazi/main.lua": "-- picker",
		"assets/yazi/plugins/yazipane-pairs.yazi/main.lua":  "-- pairs",
		"assets/yazi/plugins/yazipane-report.yazi/main.lua": "-- report",
		"assets/yazi/plugins/yazipane-text.yazi/main.lua":   "-- text",
	}
	for path, content := range files {
		full := filepath.Join(tmp, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return os.DirFS(tmp)
}

func TestBuild_リンクされたプラグインをコピーする(t *testing.T) {
	tmp := t.TempDir()
	user := filepath.Join(tmp, "user")
	target := filepath.Join(tmp, "plugin")
	writeTestFile(t, target, "main.lua", "-- linked")
	plugins := filepath.Join(user, "plugins")
	if err := os.MkdirAll(plugins, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(plugins, "linked.yazi")); err != nil {
		t.Skipf("リンクを作成できません: %v", err)
	}
	out := filepath.Join(tmp, "out")
	var warnings []string
	if err := Build(out, user, fakeAssets(t), &warnings); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "plugins", "linked.yazi", "main.lua"))
	if err != nil || string(data) != "-- linked" {
		t.Fatalf("%q %v", data, err)
	}
}

func TestBuildPlugins_一覧を読めなければ生成済みプラグインを残す(t *testing.T) {
	tmp := t.TempDir()
	user := filepath.Join(tmp, "user")
	plugins := filepath.Join(user, "plugins")
	if err := os.MkdirAll(plugins, 0o777); err != nil {
		t.Fatal(err)
	}
	p, err := windows.UTF16PtrFromString(plugins)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	out := filepath.Join(tmp, "out")
	path := writeTestFile(t, out, "plugins/old.yazi/main.lua", "残す")
	if err := buildPlugins(out, user, fakeAssets(t), &[]string{}); err == nil {
		t.Fatal("一覧を読めない場合にエラーが必要")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "残す" {
		t.Fatalf("生成済みプラグインが失われた: %q %v", data, err)
	}
}

func TestBuildPlugins_壊れたリンクを無視する(t *testing.T) {
	tmp := t.TempDir()
	user := filepath.Join(tmp, "user")
	plugins := filepath.Join(user, "plugins")
	if err := os.MkdirAll(plugins, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(tmp, "missing"), filepath.Join(plugins, "broken")); err != nil {
		t.Skipf("リンクを作成できません: %v", err)
	}
	if err := buildPlugins(filepath.Join(tmp, "out"), user, fakeAssets(t), &[]string{}); err != nil {
		t.Fatal(err)
	}
}

func TestBuild_プラグインの中のリンク切れは除いて警告する(t *testing.T) {
	tmp := t.TempDir()
	user, out := filepath.Join(tmp, "user"), filepath.Join(tmp, "out")
	writeTestFile(t, user, "plugins/foo.yazi/main.lua", "-- foo")
	link, target := filepath.Join(user, "plugins", "foo.yazi", "link"), filepath.Join(tmp, "target")
	if err := os.MkdirAll(target, 0o777); err != nil {
		t.Fatal(err)
	}
	// ジャンクションは権限が無くても作れる
	if output, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, output)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	var warnings []string
	if err := Build(out, user, fakeAssets(t), &warnings); err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], link) {
		t.Fatalf("warnings = %q", warnings)
	}
	if data, err := os.ReadFile(filepath.Join(out, "plugins", "foo.yazi", "main.lua")); err != nil || string(data) != "-- foo" {
		t.Fatalf("%q %v", data, err)
	}
}

func TestBuild_読めない設定を消さずに失敗する(t *testing.T) {
	for _, name := range []string{"vfs.toml", "init.lua"} {
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			user, out := filepath.Join(tmp, "user"), filepath.Join(tmp, "out")
			src := writeTestFile(t, user, name, "普段の設定")
			dst := writeTestFile(t, out, name, "生成済みの設定")
			p, err := windows.UTF16PtrFromString(src)
			if err != nil {
				t.Fatal(err)
			}
			h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(h)
			var warnings []string
			if err := Build(out, user, fakeAssets(t), &warnings); err == nil {
				t.Fatal("読み取り失敗時にエラーが必要")
			}
			data, err := os.ReadFile(dst)
			if err != nil || string(data) != "生成済みの設定" {
				t.Fatalf("生成済みの設定: %q %v", data, err)
			}
		})
	}
}

func TestBuild_リンク先が無い設定フォルダを消さずに失敗する(t *testing.T) {
	tmp := t.TempDir()
	user, out := filepath.Join(tmp, "user"), filepath.Join(tmp, "out")
	if err := os.MkdirAll(user, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(tmp, "missing"), filepath.Join(user, "flavors")); err != nil {
		t.Skipf("リンクを作成できません: %v", err)
	}
	dst := writeTestFile(t, out, "flavors/theme/flavor.toml", "生成済み")
	var warnings []string
	if err := Build(out, user, fakeAssets(t), &warnings); err == nil {
		t.Fatal("リンク先が無い場合にエラーが必要")
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "生成済み" {
		t.Fatalf("生成済みの設定: %q %v", data, err)
	}
}

func TestBuild_普段の設定にyazipaneの設定を重ねて組み立てる(t *testing.T) {
	tmp := t.TempDir()
	assets := fakeAssets(t)

	// 普段の設定
	userDir := filepath.Join(tmp, "user")
	writeTestFile(t, userDir, "yazi.toml", "[mgr]\nsort_by = \"natural\"\n")
	writeTestFile(t, userDir, "init.lua", "-- user init")
	writeTestFile(t, userDir, "theme.toml", "[which]\ncols = 3\nseparator = ' > '\n")
	writeTestFile(t, userDir, "plugins/foo.yazi/main.lua", "-- foo")
	writeTestFile(t, userDir, "flavors/x.yazi/flavor.toml", "# flavor")
	// 前回の生成物の残り（普段の設定から消えたもの）
	outDir := filepath.Join(tmp, "out")
	writeTestFile(t, outDir, "plugins/old.yazi/main.lua", "-- old")
	writeTestFile(t, outDir, "vfs.toml", "# old vfs")

	var warnings []string
	if err := Build(outDir, userDir, assets, &warnings); err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}

	// プラグイン: 普段のもの + yazipane.yazi。普段の設定から消えたものは消す
	if _, err := os.Stat(filepath.Join(outDir, "plugins", "foo.yazi", "main.lua")); err != nil {
		t.Error("foo.yazi が無い")
	}
	if _, err := os.Stat(filepath.Join(outDir, "plugins", "yazipane.yazi", "main.lua")); err != nil {
		t.Error("yazipane.yazi が無い")
	}
	if _, err := os.Stat(filepath.Join(outDir, "plugins", "old.yazi")); err == nil {
		t.Error("old.yazi が残っている")
	}
	// そのままコピーするもの
	if _, err := os.Stat(filepath.Join(outDir, "flavors", "x.yazi", "flavor.toml")); err != nil {
		t.Error("flavors/x.yazi/flavor.toml が無い")
	}
	themeData, err := os.ReadFile(filepath.Join(outDir, "theme.toml"))
	if err != nil {
		t.Fatal(err)
	}
	which := parseTomlTable(t, string(themeData))["which"].(map[string]any)
	if n, _ := tomlToInt64(which["cols"]); n != 1 {
		t.Errorf("cols = %v, want 1", which["cols"])
	}
	if which["separator"] != " > " {
		t.Errorf("separator = %v", which["separator"])
	}
	if _, err := os.Stat(filepath.Join(outDir, "vfs.toml")); err == nil {
		t.Error("vfs.toml が残っている")
	}
	// init.lua: yazipane の初期化の後に普段の init.lua
	initData, err := os.ReadFile(filepath.Join(outDir, "init.lua"))
	if err != nil {
		t.Fatal(err)
	}
	init := string(initData)
	if !strings.HasPrefix(init, "require(\"yazipane\"):setup()") {
		t.Errorf("init.lua の先頭が違う: %q", init)
	}
	if !strings.HasSuffix(init, "-- user init") {
		t.Errorf("init.lua の末尾が違う: %q", init)
	}
	// yazi.toml / keymap.toml: TOML として重ねる
	yaziData, err := os.ReadFile(filepath.Join(outDir, "yazi.toml"))
	if err != nil {
		t.Fatal(err)
	}
	mgr := parseTomlTable(t, string(yaziData))["mgr"].(map[string]any)
	if mgr["sort_by"] != "natural" {
		t.Errorf("sort_by = %v", mgr["sort_by"])
	}
	if _, ok := mgr["ratio"]; !ok {
		t.Error("ratio が無い")
	}
	keymapData, err := os.ReadFile(filepath.Join(outDir, "keymap.toml"))
	if err != nil {
		t.Fatal(err)
	}
	keys := tomlKeysOf(t, parseTomlTable(t, string(keymapData)), "mgr", "prepend_keymap")
	found := false
	for _, k := range keys {
		if k == "<F5>" {
			found = true
		}
	}
	if !found {
		t.Errorf("keymap.toml に <F5> が無い: %v", keys)
	}
}

func TestBuild_読めない設定は警告にしてyazipaneの設定だけを使う(t *testing.T) {
	tmp := t.TempDir()
	userDir := filepath.Join(tmp, "user")
	writeTestFile(t, userDir, "keymap.toml", "[mgr\nbroken = ")
	outDir := filepath.Join(tmp, "out")

	var warnings []string
	if err := Build(outDir, userDir, fakeAssets(t), &warnings); err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "keymap.toml") {
		t.Fatalf("warnings = %v", warnings)
	}
	keymapData, err := os.ReadFile(filepath.Join(outDir, "keymap.toml"))
	if err != nil {
		t.Fatal(err)
	}
	keys := tomlKeysOf(t, parseTomlTable(t, string(keymapData)), "mgr", "prepend_keymap")
	if len(keys) == 0 || keys[0] != "<F5>" {
		t.Errorf("keys = %v", keys)
	}
}

func TestBuild_設定ファイルを開けなければ警告して既定の設定を使う(t *testing.T) {
	tmp := t.TempDir()
	userDir := filepath.Join(tmp, "user")
	path := writeTestFile(t, userDir, "keymap.toml", "[mgr]\n")
	outDir := filepath.Join(tmp, "out")

	// os.OpenFile は排他ロックにならないため、共有モード 0（排他）で直接開く
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(pathPtr, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)

	var warnings []string
	if err := Build(outDir, userDir, fakeAssets(t), &warnings); err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "keymap.toml") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestBuild_普段の設定にyazipaneyaziがあっても埋め込みのものを使う(t *testing.T) {
	tmp := t.TempDir()
	userDir := filepath.Join(tmp, "user")
	writeTestFile(t, userDir, "plugins/yazipane.yazi/main.lua", "-- 古いコピー")
	outDir := filepath.Join(tmp, "out")

	var warnings []string
	if err := Build(outDir, userDir, fakeAssets(t), &warnings); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(outDir, "plugins", "yazipane.yazi", "main.lua"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "古いコピー") {
		t.Errorf("古いコピーが使われている: %q", data)
	}
}
