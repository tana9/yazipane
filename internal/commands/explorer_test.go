package commands

import (
	"fmt"
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// testMenuParents は、実際の右クリックメニューに影響しない登録先を count 個作る。
func testMenuParents(t *testing.T, count int) []string {
	t.Helper()
	root := fmt.Sprintf(`Software\yazipane-test-%d-%s`, os.Getpid(), randomHex())
	t.Cleanup(func() {
		if err := deleteKeyTree(registry.CURRENT_USER, root); err != nil {
			t.Error(err)
		}
	})
	parents := make([]string, count)
	for i := range parents {
		parents[i] = fmt.Sprintf(`%s\%d`, root, i)
	}
	return parents
}

// createVolatileKey は再起動で消える（揮発性の）キーを作る。
func createVolatileKey(t *testing.T, path string) {
	t.Helper()
	const regOptionVolatile = 1
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	var key windows.Handle
	r, _, _ := windows.NewLazySystemDLL("advapi32.dll").NewProc("RegCreateKeyExW").Call(
		uintptr(registry.CURRENT_USER), uintptr(unsafe.Pointer(p)), 0, 0, regOptionVolatile,
		registry.ALL_ACCESS, 0, uintptr(unsafe.Pointer(&key)), 0)
	if r != 0 {
		t.Fatalf("RegCreateKeyExW: %d", r)
	}
	registry.Key(key).Close()
}

func mustReadMenu(t *testing.T, parent string) *menuEntry {
	t.Helper()
	entry, err := readMenu(parent)
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func TestRegisterMenus_すべての場所に登録し上書きもできる(t *testing.T) {
	parents := testMenuParents(t, 2)
	for _, want := range []menuEntry{{"古い", "a", "b"}, {"新しい", "c", "d"}} {
		if err := registerMenus(parents, want); err != nil {
			t.Fatal(err)
		}
		for _, p := range parents {
			if got := mustReadMenu(t, p); got == nil || *got != want {
				t.Errorf("%s: %+v", p, got)
			}
		}
	}
}

func TestRegisterMenus_失敗したら登録前の状態に戻す(t *testing.T) {
	parents := testMenuParents(t, 3)
	old := menuEntry{"古い", "a", "b"}
	if err := registerMenus(parents[:1], old); err != nil {
		t.Fatal(err)
	}
	// 揮発性のキーの下には普通のキーを作れないので、3 つ目の書き込みで失敗する
	createVolatileKey(t, parents[2])
	if got := mustReadMenu(t, parents[2]); got != nil {
		t.Fatalf("%+v", got)
	}
	if err := registerMenus(parents, menuEntry{"新しい", "c", "d"}); err == nil {
		t.Fatal("エラーにならない")
	}
	if got := mustReadMenu(t, parents[0]); got == nil || *got != old {
		t.Errorf("以前の登録: %+v", got)
	}
	if key, err := registry.OpenKey(registry.CURRENT_USER, parents[1]+`\`+menuKey, registry.READ); err == nil {
		key.Close()
		t.Error("新しく作った登録が残っている")
	}
}
