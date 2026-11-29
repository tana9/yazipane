package launch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDataDir_スモークテストの状態は通常の状態と分離する(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "yazipane")
	id := "0123456789abcdef0123456789abcdef"
	if got := dataDir(tmp, ""); got != root {
		t.Errorf("got %q, want %q", got, root)
	}
	if got := dataDir(tmp, "..\\outside"); got != root {
		t.Errorf("got %q, want %q", got, root)
	}
	want := filepath.Join(root, "smoke", id)
	if got := dataDir(tmp, id); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestResolveDirs_引数が1つなら左右とも同じフォルダ(t *testing.T) {
	tmp := t.TempDir()
	a := mkTestDirIn(t, tmp, "a")
	left, right, err := ResolveDirs([]string{a}, filepath.Join(tmp, "state"))
	if err != nil {
		t.Fatal(err)
	}
	if left != a || right != a {
		t.Errorf("got (%q, %q), want (%q, %q)", left, right, a, a)
	}
}

func TestResolveDirs_引数が2つなら左と右(t *testing.T) {
	tmp := t.TempDir()
	a := mkTestDirIn(t, tmp, "a")
	b := mkTestDirIn(t, tmp, "b")
	left, right, err := ResolveDirs([]string{a, b}, filepath.Join(tmp, "state"))
	if err != nil {
		t.Fatal(err)
	}
	if left != a || right != b {
		t.Errorf("got (%q, %q), want (%q, %q)", left, right, a, b)
	}
}

func TestResolveDirs_引数が無ければ前回のフォルダを使う(t *testing.T) {
	tmp := t.TempDir()
	a := mkTestDirIn(t, tmp, "a")
	b := mkTestDirIn(t, tmp, "b")
	state := filepath.Join(tmp, "state")
	writeTestFile(t, state, "last-left.txt", a+"\n")
	writeTestFile(t, state, "last-right.txt", b)

	left, right, err := ResolveDirs(nil, state)
	if err != nil {
		t.Fatal(err)
	}
	if left != a || right != b {
		t.Errorf("got (%q, %q), want (%q, %q)", left, right, a, b)
	}
}

func TestResolveDirs_前回の右のフォルダが消えていたら左と同じにする(t *testing.T) {
	tmp := t.TempDir()
	a := mkTestDirIn(t, tmp, "a")
	state := filepath.Join(tmp, "state")
	writeTestFile(t, state, "last-left.txt", a)
	writeTestFile(t, state, "last-right.txt", filepath.Join(tmp, "deleted"))

	left, right, err := ResolveDirs(nil, state)
	if err != nil {
		t.Fatal(err)
	}
	if left != a || right != a {
		t.Errorf("got (%q, %q), want (%q, %q)", left, right, a, a)
	}
}

func TestCheckDir_ファイルを渡すとエラー(t *testing.T) {
	tmp := t.TempDir()
	file := writeTestFile(t, tmp, "a.txt", "")
	_, err := CheckDir(file)
	if err == nil || !strings.Contains(err.Error(), "ディレクトリではありません") {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckDir_無いフォルダを渡すとエラー(t *testing.T) {
	tmp := t.TempDir()
	_, err := CheckDir(filepath.Join(tmp, "missing"))
	if err == nil || !strings.Contains(err.Error(), "ディレクトリが開けません") {
		t.Fatalf("err = %v", err)
	}
}

func TestFindExe_PATHの先頭から探し最初に見つかったものを使う(t *testing.T) {
	tmp := t.TempDir()
	_ = mkTestDirIn(t, tmp, "empty")
	first := writeTestFile(t, tmp, "a/tool.exe", "")
	writeTestFile(t, tmp, "b/tool.exe", "")
	path := filepath.Join(tmp, "empty") + ";" + filepath.Join(tmp, "a") + ";" + filepath.Join(tmp, "b")
	if got := FindExe("tool", path); got != first {
		t.Errorf("got %q, want %q", got, first)
	}
}

func TestFindExe_引用符で囲まれた項目と空の項目も扱う(t *testing.T) {
	tmp := t.TempDir()
	exe := writeTestFile(t, tmp, "with space/tool.exe", "")
	path := `;;"` + filepath.Join(tmp, "with space") + `";`
	if got := FindExe("tool", path); got != exe {
		t.Errorf("got %q, want %q", got, exe)
	}
}

func TestFindExe_scoopのshimなら実体のパス(t *testing.T) {
	tmp := t.TempDir()
	real := writeTestFile(t, tmp, "apps/tool/tool.exe", "")
	writeTestFile(t, tmp, "shims/tool.exe", "")
	writeTestFile(t, tmp, "shims/tool.shim", "path = \""+real+"\"\n")
	if got := FindExe("tool", filepath.Join(tmp, "shims")); got != real {
		t.Errorf("got %q, want %q", got, real)
	}
}

func TestFindExe_見つからなければ空(t *testing.T) {
	tmp := t.TempDir()
	if got := FindExe("tool", mkTestDirIn(t, tmp, "empty")); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestUserWeztermConfig_WEZTERM_CONFIG_FILEを優先する(t *testing.T) {
	tmp := t.TempDir()
	file := writeTestFile(t, tmp, "conf/wez.lua", "")
	writeTestFile(t, tmp, "home/.wezterm.lua", "")
	env := map[string]string{"WEZTERM_CONFIG_FILE": file}
	got := userWeztermConfig(filepath.Join(tmp, "own.lua"), func(k string) string { return env[k] }, filepath.Join(tmp, "home"))
	if abs, _ := filepath.Abs(file); got != abs {
		t.Errorf("got %q, want %q", got, abs)
	}
}

func TestUserWeztermConfig_無ければホームのconfigフォルダ次にホーム直下(t *testing.T) {
	tmp := t.TempDir()
	dotConfig := writeTestFile(t, tmp, "home/.config/wezterm/wezterm.lua", "")
	dotFile := writeTestFile(t, tmp, "home/.wezterm.lua", "")
	noEnv := func(string) string { return "" }
	home := filepath.Join(tmp, "home")
	got := userWeztermConfig(filepath.Join(tmp, "own.lua"), noEnv, home)
	if abs, _ := filepath.Abs(dotConfig); got != abs {
		t.Errorf("got %q, want %q", got, abs)
	}
	if err := os.Remove(dotConfig); err != nil {
		t.Fatal(err)
	}
	got = userWeztermConfig(filepath.Join(tmp, "own.lua"), noEnv, home)
	if abs, _ := filepath.Abs(dotFile); got != abs {
		t.Errorf("got %q, want %q", got, abs)
	}
}

func TestUserWeztermConfig_yazipaneのペインから起動されたら自分の設定は拾わず普段の設定を使う(t *testing.T) {
	tmp := t.TempDir()
	own := writeTestFile(t, tmp, "own.lua", "")
	user := writeTestFile(t, tmp, "home/.wezterm.lua", "")
	env := map[string]string{"WEZTERM_CONFIG_FILE": own}
	got := userWeztermConfig(own, func(k string) string { return env[k] }, filepath.Join(tmp, "home"))
	if abs, _ := filepath.Abs(user); got != abs {
		t.Errorf("got %q, want %q", got, abs)
	}
}

func TestUserWeztermConfig_yazipaneから渡された普段の設定の場所を最優先する(t *testing.T) {
	tmp := t.TempDir()
	own := writeTestFile(t, tmp, "own.lua", "")
	user := writeTestFile(t, tmp, "conf/user.lua", "")
	env := map[string]string{"YAZIPANE_USER_WEZTERM": user, "WEZTERM_CONFIG_FILE": own}
	got := userWeztermConfig(own, func(k string) string { return env[k] }, filepath.Join(tmp, "home"))
	if abs, _ := filepath.Abs(user); got != abs {
		t.Errorf("got %q, want %q", got, abs)
	}
}

func TestUserWeztermConfig_どこにも無ければ空(t *testing.T) {
	tmp := t.TempDir()
	env := map[string]string{"WEZTERM_CONFIG_FILE": filepath.Join(tmp, "missing.lua")}
	got := userWeztermConfig(filepath.Join(tmp, "own.lua"), func(k string) string { return env[k] }, filepath.Join(tmp, "home"))
	if got != "" {
		t.Errorf("got %q", got)
	}
}

func TestResolveShim_scoopのshimなら実体のパス(t *testing.T) {
	tmp := t.TempDir()
	real := writeTestFile(t, tmp, "apps/tool/tool.exe", "")
	shim := writeTestFile(t, tmp, "shims/tool.exe", "")
	writeTestFile(t, tmp, "shims/tool.shim", "path = \""+real+"\"\n")
	if got := ResolveShim(shim); got != real {
		t.Errorf("got %q, want %q", got, real)
	}
}

func TestResolveShim_shimでなければ空(t *testing.T) {
	tmp := t.TempDir()
	exe := writeTestFile(t, tmp, "bin/tool.exe", "")
	if got := ResolveShim(exe); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestResolveShim_shimの指す実体が無ければ空(t *testing.T) {
	tmp := t.TempDir()
	shim := writeTestFile(t, tmp, "shims/tool.exe", "")
	writeTestFile(t, tmp, "shims/tool.shim", "path = \""+filepath.Join(tmp, "missing.exe")+"\"\n")
	if got := ResolveShim(shim); got != "" {
		t.Errorf("got %q", got)
	}
}

func mkTestDirIn(t *testing.T, base, name string) string {
	t.Helper()
	p := filepath.Join(base, name)
	if err := os.MkdirAll(p, 0o777); err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}
