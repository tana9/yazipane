package main

import (
	"bytes"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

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
