package commands

import (
	"slices"
	"testing"
)

func TestComputerOf_共有を開けるコンピューターだけを残す(t *testing.T) {
	cases := []struct {
		path, name string
		want       networkComputer
		ok         bool
	}{
		{`\\NAS`, "NAS", networkComputer{Path: `\\NAS`}, true},
		{`\\NAS`, "ナス", networkComputer{Path: `\\NAS`, Name: "ナス"}, true},
		{`\\pc\`, "pc", networkComputer{Path: `\\pc`}, true},
		{`::{F02C1A0D-BE21-4350-88B0-7367FC96EF3C}\uuid:abc`, "メディアサーバー", networkComputer{}, false},
		{`NAS`, "NAS", networkComputer{}, false},
		{`\\NAS\share`, "share", networkComputer{}, false},
		{"", "", networkComputer{}, false},
	}
	for _, c := range cases {
		got, ok := computerOf(c.path, c.name)
		if got != c.want || ok != c.ok {
			t.Errorf("computerOf(%q, %q) = %v, %v（期待 %v, %v）", c.path, c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestSortComputers_名前順にして重複を除く(t *testing.T) {
	got := sortComputers([]networkComputer{{Path: `\\pc`}, {Path: `\\NAS`, Name: "ナス"}, {Path: `\\nas`}, {Path: `\\Alpha`}})
	want := []networkComputer{{Path: `\\Alpha`}, {Path: `\\NAS`, Name: "ナス"}, {Path: `\\pc`}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
