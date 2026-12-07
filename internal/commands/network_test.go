package commands

import (
	"fmt"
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

func TestSortComputers_件数が多くても表示名の有るほうを残す(t *testing.T) {
	// 要素が多いと並べ替えの方法が変わるので、表示名の無いほうを先に置いて 20 件以上にする
	var list []networkComputer
	list = append(list, networkComputer{Path: `\\nas`})
	for i := range 20 {
		list = append(list, networkComputer{Path: fmt.Sprintf(`\\pc%02d`, i)})
	}
	list = append(list, networkComputer{Path: `\\NAS`, Name: "ナス"})
	got := sortComputers(list)
	if len(got) != 21 || got[0] != (networkComputer{Path: `\\NAS`, Name: "ナス"}) {
		t.Fatalf("got %v", got[:2])
	}
}

func TestComputerList_探している途中でも並べて読める(t *testing.T) {
	var l computerList
	l.add(networkComputer{Path: `\\b`})
	l.add(networkComputer{Path: `\\a`})
	if got := l.sorted(); len(got) != 2 || got[0].Path != `\\a` {
		t.Fatalf("got %v", got)
	}
}
