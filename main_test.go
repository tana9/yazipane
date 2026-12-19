package main

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrimLeadingDashes_先頭のハイフンだけを除く(t *testing.T) {
	for in, want := range map[string]string{"--drag": "drag", "-x": "x", "a-b": "a-b", "---": "", "": ""} {
		if got := trimLeadingDashes(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestRunPluginCommand_想定外のpanicは失敗の終了コードにする(t *testing.T) {
	// panic の内容は stderr に書かれる（yazi 側の通知に使われる）。ここでは終了コードだけを確かめる
	code := runPluginCommand("--test", func([]string) int { panic("テスト用の panic") }, nil)
	if code != 1 {
		t.Fatalf("code = %d", code)
	}
	if code := runPluginCommand("--test", func(args []string) int { return len(args) + 2 }, []string{"a"}); code != 3 {
		t.Fatalf("code = %d", code)
	}
}

func Testサブコマンド_使い方の誤りはエラーにする(t *testing.T) {
	for _, name := range []string{"--transfer", "--paste", "--pairs"} {
		if _, ok := pluginCommands[name]; !ok {
			t.Fatalf("%s が pluginCommands に無い", name)
		}
	}
	// 引数が足りない場合は処理を始めずに 1 を返す（ダイアログやファイル操作を伴わない）
	if code := runPluginCommand("--transfer", pluginCommands["--transfer"], []string{"copy"}); code != 1 {
		t.Errorf("transfer: %d", code)
	}
	if code := runPluginCommand("--transfer", pluginCommands["--transfer"], []string{"delete", "a", "b"}); code != 1 {
		t.Errorf("transfer の種類: %d", code)
	}
	if code := runPluginCommand("--paste", pluginCommands["--paste"], nil); code != 1 {
		t.Errorf("paste: %d", code)
	}
}

func Testサブコマンド_exeの入出力(t *testing.T) {
	tmp := t.TempDir()
	exe := filepath.Join(tmp, "yazipane.exe")
	build := exec.Command("go", "build", "-o", exe, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("ビルド: %v\n%s", err, output)
	}
	run := func(args ...string) (int, string, string) {
		t.Helper()
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), "YAZIPANE_STATE_DIR="+tmp)
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		err := cmd.Run()
		if err == nil {
			return 0, out.String(), stderr.String()
		}
		if e, ok := err.(*exec.ExitError); ok {
			return e.ExitCode(), out.String(), stderr.String()
		}
		t.Fatal(err)
		return 0, "", ""
	}
	code, out, stderr := run("--same-dir", tmp, tmp)
	if code != 0 || out != "1" || stderr != "" {
		t.Fatalf("same-dir: %d %q %q", code, out, stderr)
	}
	code, out, stderr = run("--same-dir", tmp)
	if code != 1 || out != "" || !strings.Contains(stderr, "使い方") {
		t.Fatalf("same-dir エラー: %d %q %q", code, out, stderr)
	}
	code, out, stderr = run("--pairs", "save", "仕事", tmp, tmp)
	if code != 0 || out != "" || stderr != "" {
		t.Fatalf("pairs save: %d %q %q", code, out, stderr)
	}
	code, out, stderr = run("--pairs", "list")
	if code != 0 || out != "仕事\t"+tmp+"\t"+tmp+"\n" || stderr != "" {
		t.Fatalf("pairs list: %d %q %q", code, out, stderr)
	}
	code, out, stderr = run("--pairs", "exists", "仕事")
	if code != 0 || out != "yes\n" || stderr != "" {
		t.Fatalf("pairs exists: %d %q %q", code, out, stderr)
	}
	code, out, stderr = run("--pairs", "exists", "遊び")
	if code != 0 || out != "no\n" || stderr != "" {
		t.Fatalf("pairs exists（無い）: %d %q %q", code, out, stderr)
	}
	if err := os.WriteFile(filepath.Join(tmp, "pairs", "BROKEN.txt"), []byte("名前だけ\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	code, out, stderr = run("--pairs", "list")
	if code != 0 || out != "仕事\t"+tmp+"\t"+tmp+"\n" || !strings.Contains(stderr, "1 件") {
		t.Fatalf("pairs list（壊れたファイル）: %d %q %q", code, out, stderr)
	}
	code, out, stderr = run("--pairs", "delete", "存在しない")
	if code != 1 || out != "" || stderr == "" {
		t.Fatalf("pairs エラー: %d %q %q", code, out, stderr)
	}
	src, dst := filepath.Join(tmp, "src"), filepath.Join(tmp, "dst")
	if err := os.MkdirAll(src, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dst, 0o777); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(src, "a.txt")
	if err := os.WriteFile(file, []byte("内容"), 0o666); err != nil {
		t.Fatal(err)
	}
	code, out, stderr = run("--transfer", "copy", dst, file)
	if code != 0 || out != "1 0 0" || stderr != "" {
		t.Fatalf("transfer: %d %q %q", code, out, stderr)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "a.txt")); err != nil || string(data) != "内容" {
		t.Fatalf("コピー先: %q %v", data, err)
	}
	// コマンドラインの上限を超える数のパスは標準入力で渡す
	many := filepath.Join(tmp, "many")
	if err := os.MkdirAll(many, 0o777); err != nil {
		t.Fatal(err)
	}
	var list strings.Builder
	for i := range 400 {
		p := filepath.Join(many, fmt.Sprintf("%03d-%s.txt", i, strings.Repeat("長", 30)))
		if err := os.WriteFile(p, nil, 0o666); err != nil {
			t.Fatal(err)
		}
		list.WriteString(p + "\n")
	}
	transfer := exec.Command(exe, "--transfer", "copy", dst, "--paths-from-stdin")
	transfer.Stdin = strings.NewReader(list.String() + "\n")
	if output, err := transfer.CombinedOutput(); err != nil || string(output) != "400 0 0" {
		t.Fatalf("transfer（標準入力）: %v %q", err, output)
	}
	file2 := filepath.Join(src, "別のファイル.txt")
	missing := filepath.Join(src, "見つからない.txt")
	if err := os.WriteFile(file2, []byte("内容"), 0o666); err != nil {
		t.Fatal(err)
	}
	code, out, stderr = run("--transfer", "copy", dst, file2, missing)
	want := "1 0 1\nerror " + hex.EncodeToString([]byte(missing))
	if code != 0 || out != want || stderr != "" {
		t.Fatalf("transfer 部分失敗: %d %q %q", code, out, stderr)
	}
	missingOnly := filepath.Join(src, "missing")
	code, out, stderr = run("--transfer", "copy", dst, missingOnly)
	if code != 5 || out != "\nerror "+hex.EncodeToString([]byte(missingOnly)) || stderr == "" {
		t.Fatalf("transfer エラー: %d %q %q", code, out, stderr)
	}
}
