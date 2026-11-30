package launch

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestInstances_記録を読み戻せる(t *testing.T) {
	tmp := t.TempDir()
	file, err := NewInstances(tmp).Add(100, 101, 4242)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := ParseInstance(file)
	if !ok || entry != (InstanceEntry{file, 100, 101, 4242}) {
		t.Fatalf("got %+v, ok=%v", entry, ok)
	}
}

func TestInstances_公開に失敗しても一時ファイルを消す(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "occupied.txt")
	if err := os.Mkdir(file, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := publishInstance(file, "1\n2\n3\n"); err == nil {
		t.Fatal("公開が成功した")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "occupied.txt" {
		t.Fatalf("残ったファイル: %v %v", entries, err)
	}
}

func TestReuse_移動失敗後もウィンドウを前面に出す(t *testing.T) {
	var calls []string
	emit := func(_ string, id uint64, dir string) bool {
		calls = append(calls, fmt.Sprintf("cd %d %s", id, dir))
		return false
	}
	find := func(pid int) uintptr { calls = append(calls, fmt.Sprintf("find %d", pid)); return 5 }
	iconic := func(uintptr) bool { calls = append(calls, "iconic"); return true }
	restore := func(uintptr) { calls = append(calls, "restore") }
	focus := func(uintptr) { calls = append(calls, "focus") }
	entry := InstanceEntry{LeftID: 1, RightID: 2, WeztermPID: 3}
	if !reuse(entry, "ya", "left", "right", emit, find, iconic, restore, focus) {
		t.Fatal("再利用できない")
	}
	if got := fmt.Sprint(calls); got != "[cd 1 left cd 2 right find 3 iconic restore focus]" {
		t.Fatal(got)
	}
	calls = nil
	if reuse(entry, "", "left", "right", emit, find, iconic, restore, focus) || len(calls) != 0 {
		t.Fatal(calls)
	}
}

func TestInstances_一時ファイルは記録として読まない(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "instances")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "instance-incomplete.tmp")
	if err := os.WriteFile(file, []byte("途中"), 0o666); err != nil {
		t.Fatal(err)
	}
	if got := NewInstances(tmp).Alive(); len(got) != 0 {
		t.Fatal(got)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
}

func TestInstances_壊れた記録は読まない(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "instances")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "1.txt")
	if err := os.WriteFile(file, []byte("abc\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, ok := ParseInstance(file); ok {
		t.Error("ok であるべきではない")
	}
}

func TestInstances_終了済みの記録は消す(t *testing.T) {
	tmp := t.TempDir()
	instances := NewInstances(tmp)
	// 存在しない PID（WezTerm ではない）を記録する
	file, err := instances.Add(1, 2, 2147483647)
	if err != nil {
		t.Fatal(err)
	}
	if alive := instances.Alive(); len(alive) != 0 {
		t.Errorf("got %v", alive)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("ファイルが残っている")
	}
}

func TestInstances_生きていてもWezTermでないプロセスの記録は消す(t *testing.T) {
	tmp := t.TempDir()
	instances := NewInstances(tmp)
	// PID が再利用されて、別のプロセスになっていた場合（自分自身の PID を使う）
	file, err := instances.Add(1, 2, os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if alive := instances.Alive(); len(alive) != 0 {
		t.Errorf("got %v", alive)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("ファイルが残っている")
	}
}

func TestInstances_記録のフォルダが無ければ空(t *testing.T) {
	tmp := t.TempDir()
	if alive := NewInstances(filepath.Join(tmp, "missing")).Alive(); len(alive) != 0 {
		t.Errorf("got %v", alive)
	}
}

func TestRemoveInstance_無いファイルでも例外を外に出さない(t *testing.T) {
	tmp := t.TempDir()
	RemoveInstance(filepath.Join(tmp, "missing.txt"))
}
