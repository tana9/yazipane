package commands

import (
	"testing"

	"github.com/tana9/yazipane/internal/interop"
)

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
