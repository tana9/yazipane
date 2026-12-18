package commands

import (
	"bufio"
	"bytes"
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

	// exitNotShiftJIS は Shift_JIS と判断できなかったときの終了コード（プラグインは yazi の既定の表示に戻す）。
	exitNotShiftJIS = 2
)

// Decode は --decode <パス> <行数>: Shift_JIS（コードページ 932）のテキストの先頭から指定の行数を UTF-8 で書く。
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

	ok, err := decodeShiftJIS(f, os.Stdout, lines)
	if err != nil {
		return writeCommandErr(common.Errorf("ファイルを変換できません: %s", args[0]))
	}
	if !ok {
		writeErr(common.Errorf("Shift_JIS のテキストではありません: %s", args[0]))
		return exitNotShiftJIS
	}
	return 0
}

// decodeShiftJIS は r が Shift_JIS なら先頭から lines 行を UTF-8 で w に書く。違えば何も書かずに false を返す。
func decodeShiftJIS(r io.Reader, w io.Writer, lines int) (bool, error) {
	br := bufio.NewReaderSize(r, decodeSampleSize)
	sample, err := br.Peek(decodeSampleSize)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	if !isShiftJIS(sample) {
		return false, nil
	}

	var raw []byte
	for range lines {
		line, err := readCappedLine(br)
		raw = append(raw, line...)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return false, err
		}
	}
	// 先頭より後ろに壊れた文字があっても、そこだけを置き換えて残りは読めるようにする
	text, err := fromShiftJIS(raw, 0)
	if err != nil {
		return false, err
	}
	_, err = w.Write(printable(text))
	return true, err
}

// readCappedLine は改行までを読む。decodeMaxLine を超えた分は捨てる。
func readCappedLine(br *bufio.Reader) ([]byte, error) {
	var line []byte
	capped := false
	for {
		part, err := br.ReadSlice('\n')
		if !capped {
			line = append(line, part...)
			if len(line) > decodeMaxLine {
				capped = true
				line = append(trimPartialChar(line[:decodeMaxLine]), '\n')
			}
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}

// isShiftJIS は sample が UTF-8 ではなく Shift_JIS として読めるかを返す。
func isShiftJIS(sample []byte) bool {
	sample = trimPartialChar(sample)
	if len(sample) == 0 || bytes.IndexByte(sample, 0) >= 0 {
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
	if invalid == 0 || valid >= invalid {
		return false
	}
	_, err := fromShiftJIS(sample, mbErrInvalidChars)
	return err == nil
}

// trimPartialChar は途中で切れた末尾の 2 バイト文字の 1 バイト目を除く。
func trimPartialChar(b []byte) []byte {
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
