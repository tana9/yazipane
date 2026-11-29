package launch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowPlacement_記録した形式を読み戻せる(t *testing.T) {
	s := SavedPlacement{true, 10, 20, 1210, 820}
	got, ok := ParseSavedPlacement(s.String())
	if !ok || got != s {
		t.Fatalf("got %+v, ok=%v", got, ok)
	}
}

func TestWindowPlacement_壊れた記録は使わない(t *testing.T) {
	cases := []string{
		"",
		"1 2 3",
		"0 a 0 800 600",
		"0 0 0 50 50", // 小さすぎる
	}
	for _, text := range cases {
		if _, ok := ParseSavedPlacement(text); ok {
			t.Errorf("ParseSavedPlacement(%q) は ok であるべきではない", text)
		}
	}
}

func TestWindowPlacement_Load_画面の中の位置なら使う(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "window.txt"), []byte("0 100 100 900 700\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	got, ok := LoadPlacement(tmp)
	want := SavedPlacement{false, 100, 100, 900, 700}
	if !ok || got != want {
		t.Fatalf("got %+v, ok=%v, want %+v", got, ok, want)
	}
}

func TestWindowPlacement_Load_どのモニターにも映らない位置なら使わない(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "window.txt"), []byte("0 -100000 -100000 -99000 -99000\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadPlacement(tmp); ok {
		t.Error("ok であるべきではない")
	}
}

func TestWindowPlacement_Load_記録が無ければfalse(t *testing.T) {
	tmp := t.TempDir()
	if _, ok := LoadPlacement(tmp); ok {
		t.Error("ok であるべきではない")
	}
}

func TestWindowPlacement_Save_Loadで読み戻せる(t *testing.T) {
	tmp := t.TempDir()
	s := SavedPlacement{true, 100, 100, 900, 700}
	SavePlacement(tmp, s)
	got, ok := LoadPlacement(tmp)
	if !ok || got != s {
		t.Fatalf("got %+v, ok=%v, want %+v", got, ok, s)
	}
}
