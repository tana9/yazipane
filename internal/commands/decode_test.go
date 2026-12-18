package commands

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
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

func decodeString(t *testing.T, data []byte, lines int) (string, bool) {
	t.Helper()
	var out bytes.Buffer
	ok, err := decodeText(bytes.NewReader(data), &out, lines)
	if err != nil {
		t.Fatal(err)
	}
	return out.String(), ok
}

func TestDecodeShiftJIS_UTF8に変換する(t *testing.T) {
	for _, s := range []string{"日本語\n", "表示ソース能\n", "ｶﾀｶﾅ\n", "①㈱髙﨑\n", "name,氏名\n", "改行なし"} {
		if got, ok := decodeString(t, toShiftJIS(t, s), 10); !ok || got != s {
			t.Errorf("%q: got %q %v", s, got, ok)
		}
	}
}

func TestDecodeShiftJIS_指定の行数だけを書く(t *testing.T) {
	data := toShiftJIS(t, "一\r\n二\r\n三\r\n")
	if got, ok := decodeString(t, data, 2); !ok || got != "一\n二\n" {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestDecodeShiftJIS_制御文字を記号にする(t *testing.T) {
	data := toShiftJIS(t, "赤\x1b[31m\tタブ\x7f\r次")
	if got, ok := decodeString(t, data, 5); !ok || got != "赤␛[31m\tタブ␡\n次" {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestDecodeText_判断できないものは変換しない(t *testing.T) {
	for name, data := range map[string][]byte{
		"空":              nil,
		"ASCII":          []byte("hello\n"),
		"UTF-8":          []byte("日本語\n"),
		"一部が壊れた UTF-8":   []byte("日本語のテキスト\xe3\x81\n続き\n"),
		"NUL を含む":        append(toShiftJIS(t, "日本語"), 0),
		"BOM の無い UTF-16": {0x42, 0x30, 0x0A, 0x00},
		"Latin-1":        []byte("caf\xe9 au lait\n"),
	} {
		if got, ok := decodeString(t, data, 10); ok || got != "" {
			t.Errorf("%s: got %q %v", name, got, ok)
		}
	}
}

func TestDecodeShiftJIS_判定範囲の境目で文字が切れても変換する(t *testing.T) {
	line := strings.Repeat("あ", 50) + "\n"
	want := "a" + strings.Repeat(line, decodeSampleSize/101+10)
	if got, ok := decodeString(t, toShiftJIS(t, want), 1<<20); !ok || got != want {
		t.Fatalf("長さ %d（期待 %d） %v", len(got), len(want), ok)
	}
}

func TestDecodeShiftJIS_長すぎる行は文字の切れ目で打ち切る(t *testing.T) {
	data := toShiftJIS(t, "a"+strings.Repeat("あ", decodeSampleSize)+"\n次の行\n")
	got, ok := decodeString(t, data, 2)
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

// toEUCJP はテスト用に UTF-8 の文字列を EUC-JP のバイト列にする（Shift_JIS から計算で移す）。
func toEUCJP(t *testing.T, s string) []byte {
	t.Helper()
	var out []byte
	for b := toShiftJIS(t, s); len(b) > 0; {
		switch c := b[0]; {
		case c < 0x80:
			out, b = append(out, c), b[1:]
		case c >= 0xA1 && c <= 0xDF:
			out, b = append(out, 0x8E, c), b[1:]
		default:
			if c >= 0xE0 {
				c -= 0x40
			}
			row, trail := (c-0x81)*2, b[1]
			if trail >= 0x9F {
				row, trail = row+1, trail-0x9F
			} else {
				if trail > 0x7F {
					trail--
				}
				trail -= 0x40
			}
			out, b = append(out, row+0xA1, trail+0xA1), b[2:]
		}
	}
	return out
}

func toUTF16(s string, order binary.AppendByteOrder) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune("\ufeff" + s)) {
		out = order.AppendUint16(out, u)
	}
	return out
}

func TestToEUCJP_既知のバイト列になる(t *testing.T) {
	// 「日本語ｱ」の EUC-JP
	want := []byte{0xC6, 0xFC, 0xCB, 0xDC, 0xB8, 0xEC, 0x8E, 0xB1}
	if got := toEUCJP(t, "日本語ｱ"); !bytes.Equal(got, want) {
		t.Fatalf("got % X", got)
	}
}

func TestDecodeText_EUCJPを変換する(t *testing.T) {
	for _, s := range []string{"日本語のテキスト\n", "表示ソース能\n", "漢字\n", "ｶﾅ混じりの文\n", "①番目です\n", "熙 の字\n"} {
		if got, ok := decodeString(t, toEUCJP(t, s), 10); !ok || got != s {
			t.Errorf("%q: got %q %v", s, got, ok)
		}
	}
}

func TestDecodeText_補助漢字は代わりの記号にする(t *testing.T) {
	data := append(toEUCJP(t, "これは"), 0x8F, 0xB0, 0xA1, '\n')
	if got, ok := decodeString(t, data, 1); !ok || got != "これは〓\n" {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestDecodeText_半角カナだけのShiftJISをEUCJPと間違えない(t *testing.T) {
	for _, s := range []string{"ｶﾀｶﾅ\n", "ﾃｽﾄ\n", "ｱｲｳｴ ｵｶｷｸ\n"} {
		if got, ok := decodeString(t, toShiftJIS(t, s), 10); !ok || got != s {
			t.Errorf("%q: got %q %v", s, got, ok)
		}
	}
}

func TestDecodeText_UTF16を変換する(t *testing.T) {
	const s = "日本語\r\n𠮷野家😀\r\n三行目\r\n"
	for name, order := range map[string]binary.AppendByteOrder{"LE": binary.LittleEndian, "BE": binary.BigEndian} {
		if got, ok := decodeString(t, toUTF16(s, order), 2); !ok || got != "日本語\n𠮷野家😀\n" {
			t.Errorf("%s: got %q %v", name, got, ok)
		}
	}
}

func TestDecodeText_壊れたUTF16でも残りを表示する(t *testing.T) {
	data := append(toUTF16("前", binary.LittleEndian), 0x00, 0xD8, 'a', 0, 'b')
	if got, ok := decodeString(t, data, 1); !ok || got != "前\ufffda\ufffd" {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestDecodeText_UTF32は変換しない(t *testing.T) {
	if got, ok := decodeString(t, []byte{0xFF, 0xFE, 0, 0, 'a', 0, 0, 0}, 1); ok || got != "" {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestDecodeText_EUCJPとUTF16も長い行を文字の切れ目で打ち切る(t *testing.T) {
	s := "a" + strings.Repeat("あ", decodeSampleSize) + "\n次の行\n"
	for name, tc := range map[string]struct {
		data []byte
		n    int
	}{
		"EUC-JP": {toEUCJP(t, s), (decodeMaxLine - 1) / 2},
		"UTF-16": {toUTF16(s, binary.LittleEndian), (decodeMaxLine - 1) / 3},
	} {
		got, ok := decodeString(t, tc.data, 2)
		if want := "a" + strings.Repeat("あ", tc.n) + "\n次の行\n"; !ok || got != want {
			t.Errorf("%s: 長さ %d（期待 %d） %v", name, len(got), len(want), ok)
		}
	}
}
