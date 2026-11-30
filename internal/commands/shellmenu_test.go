package commands

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/tana9/yazipane/internal/interop"
)

func TestContextMenu_構造体のポインタ配置(t *testing.T) {
	var info cmInvokeCommandInfoEx
	var want uintptr = 48
	if unsafe.Sizeof(uintptr(0)) == 8 {
		want = 80
	}
	if got := unsafe.Offsetof(info.lpDirectoryW); got != want {
		t.Fatalf("ディレクトリのオフセット: %d", got)
	}
}

func TestParseAtArg_先頭のセル位置を読み残りをパスにする(t *testing.T) {
	for _, c := range []struct {
		args     []string
		col, row int
		haveAt   bool
		paths    string
	}{
		{[]string{"--at", "3", "7", `C:\a`, `C:\b`}, 3, 7, true, `C:\a|C:\b`},
		{[]string{`C:\a`}, 0, 0, false, `C:\a`},
		// 数字でなければ位置は使わず、マウスの位置に出す（パスとしても扱わない）
		{[]string{"--at", "x", "7", `C:\a`}, 0, 0, false, `C:\a`},
		// 値が足りなければ --at もパスとして扱う（存在しないパスとしてエラーになる）
		{[]string{"--at", "3"}, 0, 0, false, "--at|3"},
	} {
		col, row, haveAt, paths := parseAtArg(c.args)
		if col != c.col || row != c.row || haveAt != c.haveAt || strings.Join(paths, "|") != c.paths {
			t.Errorf("%q: got %d %d %v %q", c.args, col, row, haveAt, paths)
		}
	}
}

func TestHandleMenuMessage_サブメニュー用のインターフェースが無ければ素通りする(t *testing.T) {
	for _, msg := range []uintptr{wmInitMenuPopup, wmDrawItem, wmMeasureItem, wmMenuChar, wmNull} {
		if _, handled := handleMenuMessage(msg, 0, 0); handled {
			t.Errorf("0x%X を処理した", msg)
		}
	}
}

func TestPaneGeometryPath_ペインごとに分離し不正な識別子は使わない(t *testing.T) {
	left := paneGeometryPath(`C:\state`, "11")
	right := paneGeometryPath(`C:\state`, "12")
	if left == "" || right == "" || left == right {
		t.Fatalf("%q %q", left, right)
	}
	for _, id := range []string{"", "../11", "1\\2", "left"} {
		if got := paneGeometryPath(`C:\state`, id); got != "" {
			t.Errorf("%q: %q", id, got)
		}
	}
}

func TestCellToScreenPoint_ペインの左上なら行のすぐ下に出る(t *testing.T) {
	pane := paneGeometry{Left: 0, Top: 0, Width: 120, Height: 30, PixelWidth: 1200, PixelHeight: 600}
	origin := interop.POINT{X: 100, Y: 200}

	got := cellToScreenPoint(origin, pane, 0, 0)

	want := interop.POINT{X: 100, Y: 200 + 20}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestCellToScreenPoint_ペインの左上オフセットと余白と列行を反映する(t *testing.T) {
	pane := paneGeometry{
		Left: 60, Top: 0, Width: 60, Height: 30, PixelWidth: 600, PixelHeight: 600,
		PaddingLeft: 8, PaddingTop: 4,
	}
	origin := interop.POINT{X: 0, Y: 0}

	got := cellToScreenPoint(origin, pane, 2, 3)

	want := interop.POINT{X: 8 + (60+2)*10, Y: 4 + (3+1)*20}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParsePaneGeometry_正しい形式を読む(t *testing.T) {
	g, ok := parsePaneGeometry("0 0 120 30 1200 600 8 4")
	if !ok {
		t.Fatal("ok = false, want true")
	}
	want := paneGeometry{Left: 0, Top: 0, Width: 120, Height: 30, PixelWidth: 1200, PixelHeight: 600, PaddingLeft: 8, PaddingTop: 4}
	if g != want {
		t.Fatalf("got %+v, want %+v", g, want)
	}
}

func TestParsePaneGeometry_項目数が違えば読めない(t *testing.T) {
	if _, ok := parsePaneGeometry("0 0 120 30"); ok {
		t.Fatal("ok = true, want false")
	}
}

func TestParsePaneGeometry_数字でなければ読めない(t *testing.T) {
	if _, ok := parsePaneGeometry("0 0 abc 30 1200 600 8 4"); ok {
		t.Fatal("ok = true, want false")
	}
}

func TestParsePaneGeometry_大きさが0以下なら読めない(t *testing.T) {
	if _, ok := parsePaneGeometry("0 0 0 30 1200 600 8 4"); ok {
		t.Fatal("ok = true, want false (width=0)")
	}
	if _, ok := parsePaneGeometry("0 0 120 0 1200 600 8 4"); ok {
		t.Fatal("ok = true, want false (height=0)")
	}
}
