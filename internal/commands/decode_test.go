package commands

import (
	"bytes"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// toShiftJIS はテスト用に UTF-8 の文字列を Shift_JIS のバイト列にする。
func toShiftJIS(t *testing.T, s string) []byte {
	t.Helper()
	wide, err := windows.UTF16FromString(s)
	if err != nil {
		t.Fatal(err)
	}
	wide = wide[:len(wide)-1]
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("WideCharToMultiByte")
	buf := make([]byte, len(wide)*2)
	n, _, err := proc.Call(codePageShiftJIS, 0, uintptr(unsafe.Pointer(&wide[0])), uintptr(len(wide)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	if n == 0 {
		t.Fatal(err)
	}
	return buf[:n]
}

func decodeText(t *testing.T, data []byte, lines int) (string, bool) {
	t.Helper()
	var out bytes.Buffer
	ok, err := decodeShiftJIS(bytes.NewReader(data), &out, lines)
	if err != nil {
		t.Fatal(err)
	}
	return out.String(), ok
}

func TestDecodeShiftJIS_UTF8に変換する(t *testing.T) {
	for _, s := range []string{"日本語\n", "表示ソース能\n", "ｶﾀｶﾅ\n", "①㈱髙﨑\n", "name,氏名\n", "改行なし"} {
		if got, ok := decodeText(t, toShiftJIS(t, s), 10); !ok || got != s {
			t.Errorf("%q: got %q %v", s, got, ok)
		}
	}
}

func TestDecodeShiftJIS_指定の行数だけを書く(t *testing.T) {
	data := toShiftJIS(t, "一\r\n二\r\n三\r\n")
	if got, ok := decodeText(t, data, 2); !ok || got != "一\n二\n" {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestDecodeShiftJIS_制御文字を記号にする(t *testing.T) {
	data := toShiftJIS(t, "赤\x1b[31m\tタブ\x7f\r次")
	if got, ok := decodeText(t, data, 5); !ok || got != "赤␛[31m\tタブ␡\n次" {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestDecodeShiftJIS_ShiftJIS以外は変換しない(t *testing.T) {
	for name, data := range map[string][]byte{
		"空":            nil,
		"ASCII":        []byte("hello\n"),
		"UTF-8":        []byte("日本語\n"),
		"一部が壊れた UTF-8": []byte("日本語のテキスト\xe3\x81\n続き\n"),
		"NUL を含む":      append(toShiftJIS(t, "日本語"), 0),
		"Latin-1":      []byte("caf\xe9 au lait\n"),
	} {
		if got, ok := decodeText(t, data, 10); ok || got != "" {
			t.Errorf("%s: got %q %v", name, got, ok)
		}
	}
}

func TestDecodeShiftJIS_判定範囲の境目で文字が切れても変換する(t *testing.T) {
	line := strings.Repeat("あ", 50) + "\n"
	want := "a" + strings.Repeat(line, decodeSampleSize/101+10)
	if got, ok := decodeText(t, toShiftJIS(t, want), 1<<20); !ok || got != want {
		t.Fatalf("長さ %d（期待 %d） %v", len(got), len(want), ok)
	}
}

func TestDecodeShiftJIS_長すぎる行は文字の切れ目で打ち切る(t *testing.T) {
	data := toShiftJIS(t, "a"+strings.Repeat("あ", decodeSampleSize)+"\n次の行\n")
	got, ok := decodeText(t, data, 2)
	want := "a" + strings.Repeat("あ", (decodeMaxLine-1)/2) + "\n次の行\n"
	if !ok || got != want {
		t.Fatalf("長さ %d（期待 %d） %v", len(got), len(want), ok)
	}
}

func TestDecode_使い方の誤りとファイルの無い場合はエラーにする(t *testing.T) {
	for _, args := range [][]string{nil, {"a"}, {"a", "0"}, {"a", "x"}, {t.TempDir() + `\無い.txt`, "1"}} {
		if code := Decode(args); code != 1 {
			t.Errorf("%v: code = %d", args, code)
		}
	}
}
