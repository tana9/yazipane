package commands

import (
	"slices"
	"strings"
	"testing"
)

func TestExpandStdinPaths_標準入力のパスを引数の後ろに足す(t *testing.T) {
	got, err := ExpandStdinPaths([]string{"copy", `D:\先`, stdinPathsFlag}, strings.NewReader("C:\\a b.txt\nC:\\日本語.txt\n\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"copy", `D:\先`, `C:\a b.txt`, `C:\日本語.txt`}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestExpandStdinPaths_指定が無ければ標準入力を読まない(t *testing.T) {
	args := []string{"copy", `D:\先`, `C:\a.txt`}
	got, err := ExpandStdinPaths(args, nil)
	if err != nil || !slices.Equal(got, args) {
		t.Fatalf("%q %v", got, err)
	}
}

func TestExpandStdinPaths_途中で切れた一覧はエラーにする(t *testing.T) {
	for _, input := range []string{"", "C:\\a.txt\n", "C:\\a.txt\nC:\\b"} {
		if got, err := ExpandStdinPaths([]string{stdinPathsFlag}, strings.NewReader(input)); err == nil {
			t.Errorf("%q: エラーにならない: %q", input, got)
		}
	}
}
