package commands

import (
	"os"
	"strings"
	"testing"
)

func TestFormatSize_容量を単位つきで表す(t *testing.T) {
	cases := []struct {
		bytes uint64
		want  string
	}{
		{0, "0 B"},
		{1023, "1023 B"},
		{1536, "1.5 KB"},
		{1024 * 1024 * 1024 * 500, "500 GB"},
		{1024 * 1024 * 1024 * 1024 * 3, "3 TB"},
	}
	for _, c := range cases {
		if got := formatSize(c.bytes); got != c.want {
			t.Errorf("formatSize(%d) = %q, want %q", c.bytes, got, c.want)
		}
	}
}

func TestDescribe_システムドライブは空き容量を含む(t *testing.T) {
	root := os.Getenv("SystemDrive") + `\`
	text, unc := describe(root)
	if !strings.Contains(text, "空き") || unc != "" {
		t.Errorf("describe(%q) = %q, %q、「空き」を含まないか、割り当て先がある", root, text, unc)
	}
}

func TestOneLine_改行とタブを空白にする(t *testing.T) {
	if got := oneLine("a\tb\r\nc"); got != "a b  c" {
		t.Fatalf("got %q", got)
	}
}
