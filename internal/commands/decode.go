package commands

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
)

const (
	codePageShiftJIS  = 932
	mbErrInvalidChars = 0x8

	// 文字コードは先頭のこの範囲だけで決める（スクロールのたびに判定が変わらないように）。
	decodeSampleSize = 256 * 1024
	// 改行の無い巨大なファイルで出力が膨らまないよう、1 行はここまでにする。
	decodeMaxLine = 64 * 1024

	// exitUnknownEncoding は文字コードを判断できなかったときの終了コード（プラグインは yazi の既定の表示に戻す）。
	exitUnknownEncoding = 2
)

// Decode は --decode <パス> <行数>: UTF-8 以外（Shift_JIS / EUC-JP / BOM 付きの UTF-16）のテキストの
// 先頭から指定の行数を UTF-8 で書く。
func Decode(args []string) int {
	if len(args) != 2 {
		return writeCommandErr(common.Errorf("使い方: --decode <パス> <行数>"))
	}
	lines, err := strconv.Atoi(args[1])
	if err != nil || lines <= 0 {
		return writeCommandErr(common.Errorf("行数は 1 以上の整数で指定してください: %s", args[1]))
	}
	f, err := os.Open(args[0])
	if err != nil {
		return writeCommandErr(common.Errorf("ファイルを開けません: %s", args[0]))
	}
	defer f.Close()

	ok, err := decodeText(f, os.Stdout, lines)
	if err != nil {
		return writeCommandErr(common.Errorf("ファイルを変換できません: %s", args[0]))
	}
	if !ok {
		writeErr(common.Errorf("変換できる文字コードではありません: %s", args[0]))
		return exitUnknownEncoding
	}
	return 0
}

// decodeText は r の先頭から lines 行を UTF-8 で w に書く。文字コードを判断できなければ何も書かずに false を返す。
func decodeText(r io.Reader, w io.Writer, lines int) (bool, error) {
	br := bufio.NewReaderSize(r, decodeSampleSize)
	sample, err := br.Peek(decodeSampleSize)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}

	var trim func([]byte) []byte
	var decode func([]byte) (string, error)
	if order := utf16Order(sample); order != nil {
		if _, err := br.Discard(2); err != nil {
			return false, err
		}
		// 改行の位置が 1 バイト単位では分からないので、先に UTF-8 にしてから行に分ける
		br = bufio.NewReader(&utf16Reader{src: br, order: order})
		trim = trimPartialUTF8
		decode = func(b []byte) (string, error) { return string(b), nil }
	} else if !isLegacyJapanese(sample) {
		return false, nil
	} else if isEUCJP(sample) {
		trim = trimPartialEUCJP
		decode = func(b []byte) (string, error) { return fromShiftJIS(eucToShiftJIS(b), 0) }
	} else if isShiftJIS(sample) {
		trim = trimPartialShiftJIS
		// 先頭より後ろに壊れた文字があっても、そこだけを置き換えて残りは読めるようにする
		decode = func(b []byte) (string, error) { return fromShiftJIS(b, 0) }
	} else {
		return false, nil
	}

	var raw []byte
	for range lines {
		line, err := readCappedLine(br, trim)
		raw = append(raw, line...)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return false, err
		}
	}
	text, err := decode(raw)
	if err != nil {
		return false, err
	}
	_, err = w.Write(printable(text))
	return true, err
}

// readCappedLine は改行までを読む。decodeMaxLine を超えた分は捨て、trim で文字の切れ目にそろえる。
func readCappedLine(br *bufio.Reader, trim func([]byte) []byte) ([]byte, error) {
	var line []byte
	capped := false
	for {
		part, err := br.ReadSlice('\n')
		if !capped {
			line = append(line, part...)
			if len(line) > decodeMaxLine {
				capped = true
				line = append(trim(line[:decodeMaxLine]), '\n')
			}
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}

// ---- UTF-16 ----

// utf16Order は先頭の BOM から UTF-16 のバイト順を返す。UTF-16 でなければ nil。
func utf16Order(sample []byte) binary.ByteOrder {
	switch {
	case bytes.HasPrefix(sample, []byte{0xFF, 0xFE, 0, 0}): // UTF-32
		return nil
	case bytes.HasPrefix(sample, []byte{0xFF, 0xFE}):
		return binary.LittleEndian
	case bytes.HasPrefix(sample, []byte{0xFE, 0xFF}):
		return binary.BigEndian
	}
	return nil
}

// utf16Reader は UTF-16 を読みながら UTF-8 に変換する。
type utf16Reader struct {
	src   *bufio.Reader
	order binary.ByteOrder
	out   []byte // 変換済みで、まだ渡していないもの
}

func (u *utf16Reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(u.out) < len(p) {
		b, err := u.src.Peek(2)
		if len(b) < 2 {
			if !errors.Is(err, io.EOF) {
				return 0, err
			}
			if len(b) == 0 {
				break
			}
			// 2 バイトに満たない半端な末尾
			_, _ = u.src.Discard(1)
			u.out = utf8.AppendRune(u.out, utf8.RuneError)
			break
		}
		r, size := rune(u.order.Uint16(b)), 2
		if utf16.IsSurrogate(r) {
			pair, err := u.src.Peek(4)
			if err != nil && !errors.Is(err, io.EOF) {
				return 0, err
			}
			low := rune(0)
			if len(pair) == 4 {
				low = rune(u.order.Uint16(pair[2:]))
			}
			if r = utf16.DecodeRune(r, low); r != utf8.RuneError {
				size = 4
			}
		}
		if _, err := u.src.Discard(size); err != nil {
			return 0, err
		}
		u.out = utf8.AppendRune(u.out, r)
	}
	if len(u.out) == 0 {
		return 0, io.EOF
	}
	n := copy(p, u.out)
	u.out = append(u.out[:0], u.out[n:]...)
	return n, nil
}

func trimPartialUTF8(b []byte) []byte {
	i := len(b) - 1
	for i > 0 && len(b)-i < utf8.UTFMax && !utf8.RuneStart(b[i]) {
		i--
	}
	if i >= 0 && !utf8.FullRune(b[i:]) {
		return b[:i]
	}
	return b
}

// ---- Shift_JIS / EUC-JP ----

// isLegacyJapanese は sample が UTF-8 ではなく、Shift_JIS か EUC-JP の可能性があるかを返す。
func isLegacyJapanese(sample []byte) bool {
	if bytes.IndexByte(sample, 0) >= 0 {
		return false
	}
	// UTF-8 の日本語の多くは Shift_JIS としても読めてしまう。一部だけ壊れた UTF-8 を変換しないよう、
	// UTF-8 の 3 バイト以上の文字と、UTF-8 として読めないバイトの多い方で決める。
	valid, invalid := 0, 0
	for rest := sample; len(rest) > 0; {
		r, size := utf8.DecodeRune(rest)
		if r == utf8.RuneError && size == 1 {
			invalid++
		} else if size >= 3 {
			valid++
		}
		rest = rest[size:]
	}
	return invalid > valid
}

func isShiftJIS(sample []byte) bool {
	_, err := fromShiftJIS(trimPartialShiftJIS(sample), mbErrInvalidChars)
	return err == nil
}

// isEUCJP は sample が EUC-JP かを返す。
// Shift_JIS の仮名や多くの漢字は 0x81〜0x9F を含むので、ほとんどはバイトの並びだけで見分けられる。
// 半角カナだけの Shift_JIS は EUC-JP の漢字としても読めるため、全角の仮名があるか、
// 半角カナの範囲（0xA1〜0xDF）に無いバイトがあるときだけ EUC-JP とみなす。
func isEUCJP(sample []byte) bool {
	sample = trimPartialEUCJP(sample)
	evidence := false
	for i := 0; i < len(sample); {
		size := eucCharSize(sample[i:])
		if size == 0 {
			return false
		}
		if size > 1 {
			lead := sample[i]
			evidence = evidence || lead == 0xA4 || lead == 0xA5 || lead < 0xA1 || lead > 0xDF || sample[i+1] > 0xDF
		}
		i += size
	}
	if !evidence {
		return false
	}
	_, err := fromShiftJIS(eucToShiftJIS(sample), mbErrInvalidChars)
	return err == nil
}

// eucCharSize は先頭の 1 文字のバイト数を返す。EUC-JP として正しくなければ 0。
func eucCharSize(b []byte) int {
	high := func(i int) bool { return i < len(b) && b[i] >= 0xA1 && b[i] <= 0xFE }
	switch {
	case b[0] < 0x80:
		return 1
	case b[0] == 0x8E && high(1) && b[1] <= 0xDF: // 半角カナ
		return 2
	case b[0] == 0x8F && high(1) && high(2): // 補助漢字
		return 3
	case high(0) && high(1):
		return 2
	}
	return 0
}

// eucToShiftJIS は EUC-JP を Shift_JIS のバイト列にする。どちらも同じ文字の表（JIS X 0208）を使うので計算で移せる。
// Shift_JIS に無い補助漢字と、読めないバイトは「〓」にする。
func eucToShiftJIS(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		size := eucCharSize(b[i:])
		switch {
		case size == 1:
			out = append(out, b[i])
		case size == 2 && b[i] == 0x8E:
			out = append(out, b[i+1])
		case size == 2:
			row, cell := b[i]-0xA1, b[i+1]-0xA1
			lead := 0x81 + row/2
			if lead > 0x9F {
				lead += 0x40
			}
			trail := cell + 0x9F
			if row%2 == 0 {
				trail = cell + 0x40
				if trail >= 0x7F {
					trail++
				}
			}
			out = append(out, lead, trail)
		default:
			out = append(out, 0x81, 0xAC)
		}
		i += max(size, 1)
	}
	return out
}

// trimPartialShiftJIS は途中で切れた末尾の 2 バイト文字の 1 バイト目を除く。
func trimPartialShiftJIS(b []byte) []byte {
	i := 0
	for i < len(b) {
		if c := b[i]; c >= 0x81 && c <= 0x9F || c >= 0xE0 && c <= 0xFC {
			if i+1 == len(b) {
				return b[:i]
			}
			i++
		}
		i++
	}
	return b
}

// trimPartialEUCJP は途中で切れた末尾の文字を除く。
func trimPartialEUCJP(b []byte) []byte {
	for i := 0; i < len(b); {
		size := eucCharSize(b[i:])
		if size == 0 {
			if rest := len(b) - i; rest == 1 || rest == 2 && b[i] == 0x8F {
				return b[:i]
			}
			size = 1
		}
		i += size
	}
	return b
}

func fromShiftJIS(b []byte, flags uint32) (string, error) {
	if len(b) == 0 {
		return "", nil
	}
	n, err := windows.MultiByteToWideChar(codePageShiftJIS, flags, &b[0], int32(len(b)), nil, 0)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(codePageShiftJIS, flags, &b[0], int32(len(b)), &buf[0], n); err != nil {
		return "", err
	}
	return string(utf16.Decode(buf)), nil
}

// printable は改行を LF にそろえ、タブ以外の制御文字を記号（␛ など）に置き換える。
// 色付きの出力として表示するため、ファイル内のエスケープシーケンスを効かせない。
func printable(s string) []byte {
	out := make([]byte, 0, len(s))
	for i, r := range s {
		switch {
		case r == '\r' && i+1 < len(s) && s[i+1] == '\n':
			continue
		case r == '\r':
			r = '\n'
		case r == '\t' || r == '\n':
		case r < 0x20:
			r += 0x2400
		case r == 0x7F:
			r = 0x2421
		case r >= 0x80 && r < 0xA0:
			r = utf8.RuneError
		}
		out = utf8.AppendRune(out, r)
	}
	return out
}
