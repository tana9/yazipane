package common

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// fakeAssets は "assets/..." の形の埋め込みファイルを模した一時フォルダを os.DirFS で返す。
func fakeAssets(t *testing.T) (fs.FS, string) {
	t.Helper()
	tmp := t.TempDir()
	writeFile(t, filepath.Join(tmp, "assets", "wezterm.lua"), "wezterm.config_builder()")
	writeFile(t, filepath.Join(tmp, "assets", "yazi", "init.lua"), `require("yazipane"):setup()`)
	writeFile(t, filepath.Join(tmp, "assets", "yazi", "keymap.toml"), "prepend_keymap")
	writeFile(t, filepath.Join(tmp, "assets", "yazi", "plugins", "yazipane.yazi", "main.lua"), "-- main")
	return os.DirFS(tmp), tmp
}

func TestRead_埋め込んだファイルを読める(t *testing.T) {
	fsys, _ := fakeAssets(t)
	cases := []struct {
		name     string
		contains string
	}{
		{"assets/wezterm.lua", "wezterm.config_builder()"},
		{"assets/yazi/init.lua", `require("yazipane"):setup()`},
		{"assets/yazi/keymap.toml", "prepend_keymap"},
	}
	for _, c := range cases {
		data, err := Read(fsys, c.name)
		if err != nil {
			t.Fatalf("Read(%q) error: %v", c.name, err)
		}
		if string(data) != c.contains {
			t.Errorf("Read(%q) = %q", c.name, data)
		}
	}
}

func TestRead_埋め込まれていない名前はエラー(t *testing.T) {
	fsys, _ := fakeAssets(t)
	if _, err := Read(fsys, "assets/missing.lua"); err == nil {
		t.Error("expected error")
	}
}

func TestExtract_フォルダ以下をまとめて書き出す(t *testing.T) {
	fsys, tmp := fakeAssets(t)
	dst := filepath.Join(tmp, "out")
	if err := Extract(fsys, "assets/yazi/plugins", dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "yazipane.yazi", "main.lua")); err != nil {
		t.Error(err)
	}
}
