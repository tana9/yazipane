package commands

import "testing"

func TestClipboard_内容が変わっていなければ消せる(t *testing.T) {
	for _, c := range []struct {
		original, current uint32
		want              bool
	}{
		{1, 1, true}, {1, 2, false}, {0, 0, false}, {0, 1, false},
	} {
		if got := clipboardUnchanged(c.original, c.current); got != c.want {
			t.Errorf("%d %d: %v", c.original, c.current, got)
		}
	}
}
