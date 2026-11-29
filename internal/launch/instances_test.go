package launch

import (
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
