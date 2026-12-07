package commands

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/interop"
	"github.com/tana9/yazipane/internal/testutil"
)

func TestShareRoot_UNCのパスから共有の根元を取り出す(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{`\\nas\photo`, `\\nas\photo`, true},
		{`\\nas\photo\`, `\\nas\photo`, true},
		{`\\nas\photo\2024\夏`, `\\nas\photo`, true},
		{`\\?\UNC\nas\photo\a`, `\\nas\photo`, true},
		{" \\\\nas\\photo\r\n", `\\nas\photo`, true},
		{`\\nas`, "", false},
		{`\\nas\`, "", false},
		{`C:\work`, "", false},
		{`\\?\C:\work`, "", false},
		{`\\.\pipe\x`, "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := shareRoot(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("shareRoot(%q) = %q, %v（期待 %q, %v）", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestMergeShares_重複と割り当て済みの共有を除き先の説明を使う(t *testing.T) {
	got := mergeShares([]string{`\\nas\mapped`},
		[]shareCandidate{{Root: `\\nas\work`, Desc: "接続中"}, {Root: `\\NAS\Mapped\`, Desc: "接続中"}},
		[]shareCandidate{{Root: `\\nas\WORK`, Desc: "最近開いた"}, {Root: `C:\local`, Desc: "最近開いた"}, {Root: `\\srv\b\x\`, Desc: "ネットワークの場所  x"}},
	)
	want := []shareCandidate{{Root: `\\nas\work`, Desc: "接続中"}, {Root: `\\srv\b\x`, Desc: "ネットワークの場所  x"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestMergeShares_サブフォルダの割り当てでは共有の根元を除かない(t *testing.T) {
	got := mergeShares([]string{`\\fs\dept\team`},
		[]shareCandidate{{Root: `\\fs\dept`, Desc: "最近開いた"}, {Root: `\\fs\dept\team`, Desc: "ネットワークの場所  チーム"}},
	)
	want := []shareCandidate{{Root: `\\fs\dept`, Desc: "最近開いた"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestNetworkLocations_ショートカットの先が共有のものだけを返す(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"写真", "FTP", "壊れた"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, "target.lnk"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// target.lnk の無いフォルダは読まない
	if err := os.Mkdir(filepath.Join(dir, "空"), 0o755); err != nil {
		t.Fatal(err)
	}
	targets := map[string]string{"写真": `\\nas\photo\2024\`, "FTP": "ftp://example", "壊れた": ""}
	var asked []string
	got := networkLocations(dir, func(links []string) []string {
		asked = links
		out := make([]string, len(links))
		for i, l := range links {
			out[i] = targets[filepath.Base(filepath.Dir(l))]
		}
		return out
	})
	if len(asked) != 3 {
		t.Errorf("読んだショートカット: %v", asked)
	}
	// リンク先が共有の中のフォルダなら、そのフォルダへ移動する
	want := []shareCandidate{{Root: `\\nas\photo\2024`, Desc: "ネットワークの場所  写真"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := networkLocations(filepath.Join(dir, "無い"), nil); got != nil {
		t.Errorf("フォルダが無いとき: %v", got)
	}
}

func TestResolveLinkTargets_ショートカットのリンク先を読む(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "先")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "target.lnk")
	if _, err := testutil.StaRun(func() (struct{}, error) { return struct{}{}, createLink(link, target) }); err != nil {
		t.Fatalf("ショートカットを作れません: %v", err)
	}
	got := resolveLinkTargets([]string{link, filepath.Join(dir, "無い.lnk")})
	if len(got) != 2 || got[1] != "" {
		t.Fatalf("got %q", got)
	}
	// TEMP が短い名前（8.3 形式）のことがあるので、文字列ではなく同じフォルダかで比べる
	a, errA := os.Stat(got[0])
	b, errB := os.Stat(target)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Fatalf("リンク先 %q が %q と違う", got[0], target)
	}
}

// createLink は target を指すショートカットを link に作る（COM は初期化済みであること）。
func createLink(link, target string) error {
	var shellLink *win32.IShellLinkW
	clsid := syscall.GUID(clsidShellLink)
	if err := interop.Check(int32(win32.CoCreateInstance(&clsid, nil, win32.CLSCTX_INPROC_SERVER, &win32.IID_IShellLinkW, unsafe.Pointer(&shellLink)))); err != nil {
		return err
	}
	defer shellLink.Release()
	if err := interop.Check(int32(shellLink.SetPath(windows.StringToUTF16Ptr(target)))); err != nil {
		return err
	}
	var persist *win32.IPersistFile
	if err := interop.Check(int32(shellLink.QueryInterface(&win32.IID_IPersistFile, unsafe.Pointer(&persist)))); err != nil {
		return err
	}
	defer persist.Release()
	return interop.Check(int32(persist.Save(windows.StringToUTF16Ptr(link), 1)))
}

func TestRecentShares_前回のフォルダから共有を拾う(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "last-left.txt"), []byte(`\\nas\photo\2024`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "last-right.txt"), []byte(`C:\work`), 0o644); err != nil {
		t.Fatal(err)
	}
	// 開いたフォルダそのものではなく、共有の根元にする
	got := mergeShares(nil, recentShares(dir))
	want := []shareCandidate{{Root: `\\nas\photo`, Desc: "最近開いた"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := recentShares(""); got != nil {
		t.Errorf("保存先が無いとき: %v", got)
	}
}

func TestServerName_入力の形を問わずサーバー名だけを取り出す(t *testing.T) {
	for in, want := range map[string]string{"nas": "nas", `\\nas`: "nas", `\\nas\`: "nas", " 192.168.1.10 ": "192.168.1.10"} {
		if got, ok := serverName(in); !ok || got != want {
			t.Errorf("serverName(%q) = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", `\\`, `\\nas\share`, "a/b", "a\tb"} {
		if got, ok := serverName(in); ok {
			t.Errorf("serverName(%q) = %q を受け付けた", in, got)
		}
	}
}

func TestDiskShares_フォルダの共有だけを名前順にする(t *testing.T) {
	got := diskShares([]shareEntry{
		{Name: "work", Type: stypeDiskTree},
		{Name: "C$", Type: stypeDiskTree | stypeSpecial},
		{Name: "IPC$", Type: 3 | stypeSpecial},
		{Name: "printer", Type: 1},
		{Name: "Archive", Type: stypeDiskTree, Remark: "古いもの"},
		{Name: "hidden$", Type: stypeDiskTree},
		{Name: "print$", Type: stypeDiskTree, Remark: "Printer Drivers"},
	})
	var names []string
	for _, s := range got {
		names = append(names, s.Name)
	}
	if !slices.Equal(names, []string{"Archive", "work"}) {
		t.Fatalf("got %v", names)
	}
}

func TestShares_サーバー名の誤りはエラーにする(t *testing.T) {
	if code := Shares(nil); code != 1 {
		t.Errorf("引数なし: %d", code)
	}
	if code := Shares([]string{`\\nas\share`}); code != 1 {
		t.Errorf("共有まで含む: %d", code)
	}
}
