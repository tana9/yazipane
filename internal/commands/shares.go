package commands

// 共有フォルダ（\\server\share）の候補。Alt+D の一覧に、ドライブに続けて出す。
// 一覧を開くたびに呼ばれるので、サーバーに問い合わせるものは使わない（接続中の共有・
// エクスプローラーの「ネットワークの場所」・yazipane の記録は、どれもこの PC に記録されたもの）。
// ただし %APPDATA% がサーバー上にある環境（フォルダー リダイレクト）では「ネットワークの場所」の読み込みも
// ネットワーク越しになるので、linkTimeout で諦めてドライブの一覧だけを返す。
// サーバーの共有を問い合わせるのは、サーバーを指定されたとき（--shares）だけ。

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

const (
	resourceConnected = 1
	resourceTypeDisk  = 1
	errorMoreData     = 234

	stypeMask          = 0xFF
	stypeDiskTree      = 0
	stypeSpecial       = 0x80000000
	maxPreferredLength = 0xFFFFFFFF

	// shareTimeout はサーバーの共有の一覧を待つ時間。応答の無いサーバーでは SMB のタイムアウトまで待たされるため、先に諦める。
	// main.lua の通知の表示時間もこれに合わせている。
	shareTimeout = 8 * time.Second
	// linkTimeout は「ネットワークの場所」のショートカットを読むのを待つ時間（Alt+D を開くたびに読む）。
	linkTimeout = 1500 * time.Millisecond
)

var (
	netapiDLL             = windows.NewLazySystemDLL("netapi32.dll")
	procNetShareEnum      = netapiDLL.NewProc("NetShareEnum")
	procWNetOpenEnumW     = interop.Mpr.NewProc("WNetOpenEnumW")
	procWNetEnumResourceW = interop.Mpr.NewProc("WNetEnumResourceW")
	procWNetCloseEnum     = interop.Mpr.NewProc("WNetCloseEnum")

	clsidShellLink = interop.GUID("{00021401-0000-0000-C000-000000000046}")
)

// netResource は Win32 の NETRESOURCEW。
type netResource struct {
	Scope, Type, DisplayType, Usage          uint32
	LocalName, RemoteName, Comment, Provider *uint16
}

// shareInfo1 は Win32 の SHARE_INFO_1。
type shareInfo1 struct {
	Netname *uint16
	Type    uint32
	Remark  *uint16
}

// shareCandidate は Alt+D の一覧に出す共有。Root は \\server\share か、その下のフォルダ（末尾の \ なし）。
type shareCandidate struct {
	Root string
	Desc string
}

// shareRoot は UNC のパスから \\server\share の部分を取り出す。UNC でなければ ok=false。
func shareRoot(p string) (string, bool) {
	p, ok := uncPath(p)
	if !ok {
		return "", false
	}
	parts := strings.SplitN(p[2:], `\`, 3)
	return `\\` + parts[0] + `\` + parts[1], true
}

// uncPath は UNC のパス（\\server\share 以下）を、前後の空白と末尾の \ を除いた形にする。UNC でなければ ok=false。
func uncPath(p string) (string, bool) {
	p = strings.TrimSpace(p)
	if rest, ok := strings.CutPrefix(p, `\\?\UNC\`); ok {
		p = `\\` + rest
	}
	if !strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`) {
		return "", false
	}
	p = strings.TrimRight(p, `\`)
	parts := strings.SplitN(p[2:], `\`, 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", false
	}
	return p, true
}

// hiddenShare は名前が $ で終わる共有（IPC$、C$、print$ など、エクスプローラーにも出ない隠し共有）か。
func hiddenShare(name string) bool {
	return strings.HasSuffix(name, "$")
}

// mergeShares は候補を出どころの順に並べ、同じパス（大文字小文字を区別しない）と exclude にあるものを除く。
// 同じパスが複数の出どころにあるときは、先の説明を使う。exclude はドライブ文字を割り当て済みの共有で、
// 割り当て先そのものだけを除く（\\nas\photo\2024 を割り当てていても \\nas\photo は除かない）。
func mergeShares(exclude []string, groups ...[]shareCandidate) []shareCandidate {
	seen := map[string]bool{}
	for _, e := range exclude {
		if p, ok := uncPath(e); ok {
			seen[strings.ToLower(p)] = true
		}
	}
	var list []shareCandidate
	for _, g := range groups {
		for _, c := range g {
			p, ok := uncPath(c.Root)
			if !ok || seen[strings.ToLower(p)] {
				continue
			}
			seen[strings.ToLower(p)] = true
			list = append(list, shareCandidate{Root: p, Desc: c.Desc})
		}
	}
	return list
}

// listShareCandidates は Alt+D の一覧に出す共有を集める。mapped はドライブ文字を割り当て済みの共有（一覧に出ているので除く）。
func listShareCandidates(mapped []string) []shareCandidate {
	var locations []shareCandidate
	if appData := os.Getenv("APPDATA"); appData != "" {
		dir := filepath.Join(appData, `Microsoft\Windows\Network Shortcuts`)
		list, timedOut, err := runWithTimeout(linkTimeout, func() ([]shareCandidate, error) {
			return networkLocations(dir, resolveLinkTargets), nil
		})
		if timedOut || err != nil {
			common.Write(fmt.Sprintf("drives: ネットワークの場所を読めない（時間切れ=%v）: %v", timedOut, err))
		}
		locations = list
	}
	return mergeShares(mapped,
		connectedShares(),
		locations,
		recentShares(os.Getenv("YAZIPANE_STATE_DIR")),
	)
}

// connectedShares は接続中の共有（net use に出るもの）のうち、ドライブ文字の無いものを返す。
// 共有の一覧を問い合わせたときなどにできる IPC$ への接続は除く。
func connectedShares() []shareCandidate {
	var handle windows.Handle
	ret, _, _ := procWNetOpenEnumW.Call(resourceConnected, resourceTypeDisk, 0, 0, uintptr(unsafe.Pointer(&handle)))
	if ret != 0 {
		return nil
	}
	defer procWNetCloseEnum.Call(uintptr(handle))

	var list []shareCandidate
	buf := make([]byte, 16*1024)
	for {
		count := uint32(0xFFFFFFFF)
		size := uint32(len(buf))
		ret, _, _ := procWNetEnumResourceW.Call(uintptr(handle), uintptr(unsafe.Pointer(&count)),
			uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if ret == errorMoreData {
			if size <= uint32(len(buf)) {
				// 必要な大きさを返さないプロバイダーでは、同じ大きさで作り直しても進まない
				return list
			}
			buf = make([]byte, size)
			continue
		}
		if ret != 0 {
			// ERROR_NO_MORE_ITEMS（終わり）か、読めなかったとき
			return list
		}
		for _, r := range unsafe.Slice((*netResource)(unsafe.Pointer(&buf[0])), count) {
			if r.RemoteName == nil || (r.LocalName != nil && windows.UTF16PtrToString(r.LocalName) != "") {
				continue
			}
			remote := windows.UTF16PtrToString(r.RemoteName)
			if root, ok := shareRoot(remote); ok && hiddenShare(root) {
				continue
			}
			list = append(list, shareCandidate{Root: remote, Desc: "接続中"})
		}
	}
}

// networkLocations はエクスプローラーの「ネットワークの場所」（dir の下のフォルダごとの target.lnk）から共有を集める。
// リンク先が共有の中のフォルダでも、そのフォルダを候補にする（共有の根元は開けないこともあるため）。
// resolve はショートカットのパスの一覧からリンク先を返す（読めなかったものは空文字列）。
func networkLocations(dir string, resolve func([]string) []string) []shareCandidate {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names, links []string
	for _, e := range entries {
		link := filepath.Join(dir, e.Name(), "target.lnk")
		if !e.IsDir() || !fileExists(link) {
			continue
		}
		names = append(names, e.Name())
		links = append(links, link)
	}
	if len(links) == 0 {
		return nil
	}
	var list []shareCandidate
	for i, target := range resolve(links) {
		p, ok := uncPath(target)
		if !ok {
			continue
		}
		list = append(list, shareCandidate{Root: p, Desc: "ネットワークの場所  " + names[i]})
	}
	return list
}

// resolveLinkTargets はショートカット（.lnk）のリンク先を返す。読めなかったものは空文字列。
// IShellLink は STA で使うため、専用の OS スレッドで COM を初期化して読む。
func resolveLinkTargets(links []string) []string {
	targets := make([]string, len(links))
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			// ショートカットが読めないだけで、ドライブの一覧まで出なくならないようにする
			if r := recover(); r != nil {
				common.Write(fmt.Sprintf("drives: ショートカットを読めない: %v", r))
			}
		}()
		end, err := interop.ComSession()
		if err != nil {
			return
		}
		defer end()
		for i, link := range links {
			targets[i], _ = linkTarget(link)
		}
	}()
	<-done
	return targets
}

// linkTarget は 1 つのショートカットのリンク先を読む（COM は初期化済みであること）。
func linkTarget(link string) (string, error) {
	var shellLink *win32.IShellLinkW
	clsid := syscall.GUID(clsidShellLink)
	if err := interop.Check(int32(win32.CoCreateInstance(&clsid, nil, win32.CLSCTX_INPROC_SERVER, &win32.IID_IShellLinkW, unsafe.Pointer(&shellLink)))); err != nil {
		return "", err
	}
	defer shellLink.Release()

	var persist *win32.IPersistFile
	if err := interop.Check(int32(shellLink.QueryInterface(&win32.IID_IPersistFile, unsafe.Pointer(&persist)))); err != nil {
		return "", err
	}
	defer persist.Release()

	p, err := windows.UTF16PtrFromString(link)
	if err != nil {
		return "", err
	}
	if err := interop.Check(int32(persist.Load(p, win32.STGM_READ))); err != nil {
		return "", err
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	// フラグは 0（既定）。SLGP_UNCPRIORITY は Microsoft のドキュメントで「サポートされない」とされている
	hr := shellLink.GetPath(&buf[0], int32(len(buf)), nil, 0)
	if err := interop.Check(int32(hr)); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf), nil
}

// recentShares は yazipane の記録（前回の左右のフォルダ・保存したフォルダの組）にある共有の根元を返す。
// 開いたフォルダそのものではなく共有の根元にする（深いフォルダが候補に並ばないように）。
func recentShares(stateDir string) []shareCandidate {
	if stateDir == "" {
		return nil
	}
	var paths []string
	var descs []string
	for _, side := range []string{"left", "right"} {
		if data, err := os.ReadFile(filepath.Join(stateDir, "last-"+side+".txt")); err == nil {
			paths = append(paths, string(data))
			descs = append(descs, "最近開いた")
		}
	}
	if pairs, err := ListPairs(filepath.Join(stateDir, "pairs")); err == nil {
		for _, p := range pairs {
			paths = append(paths, p.Left, p.Right)
			descs = append(descs, "フォルダの組  "+p.Name, "フォルダの組  "+p.Name)
		}
	}
	var list []shareCandidate
	for i, p := range paths {
		if root, ok := shareRoot(p); ok {
			list = append(list, shareCandidate{Root: root, Desc: descs[i]})
		}
	}
	return list
}

// Shares は --shares <サーバー>: そのサーバーが公開している共有フォルダを「\\server\share\t説明」の行で書く。
// 隠し共有（C$、ADMIN$、IPC$、print$ など名前が $ で終わるもの）とプリンターは除く。
func Shares(args []string) int {
	if len(args) != 1 {
		return writeCommandErr(common.Errorf("使い方: --shares <サーバー>"))
	}
	server, ok := serverName(args[0])
	if !ok {
		return writeCommandErr(common.Errorf("サーバー名が正しくありません: %s", args[0]))
	}
	shares, timedOut, err := runWithTimeout(shareTimeout, func() ([]shareEntry, error) { return enumShares(server) })
	if timedOut {
		return writeCommandErr(common.Errorf("サーバーから応答がありません: %s", server))
	}
	if err != nil {
		return writeCommandErr(err)
	}
	for _, s := range shares {
		fmt.Fprintf(os.Stdout, `\\%s\%s`+"\t%s\n", server, oneLine(s.Name), oneLine(s.Remark))
	}
	return 0
}

// serverName は入力されたサーバー名（nas、\\nas、\\nas\ など）から名前だけを取り出す。
func serverName(s string) (string, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, `\`)
	s = strings.TrimRight(s, `\`)
	if s == "" || strings.ContainsAny(s, `\/`) || containsControl(s) {
		return "", false
	}
	return s, true
}

// shareEntry はサーバーの共有 1 つ。
type shareEntry struct {
	Name   string
	Type   uint32
	Remark string
}

// enumShares はサーバーの共有を NetShareEnum で取り、フォルダの共有だけを名前順で返す。
func enumShares(server string) ([]shareEntry, error) {
	p, err := windows.UTF16PtrFromString(`\\` + server)
	if err != nil {
		return nil, common.Errorf("サーバー名が正しくありません: %s", server)
	}
	var buf *byte
	var read, total uint32
	ret, _, _ := procNetShareEnum.Call(uintptr(unsafe.Pointer(p)), 1, uintptr(unsafe.Pointer(&buf)),
		maxPreferredLength, uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)), 0)
	if buf != nil {
		defer windows.NetApiBufferFree(buf)
	}
	switch ret {
	case 0, errorMoreData:
	case uintptr(windows.ERROR_BAD_NETPATH), uintptr(windows.ERROR_BAD_NET_NAME):
		return nil, common.Errorf("サーバーが見つかりません: %s", server)
	case uintptr(windows.ERROR_ACCESS_DENIED):
		return nil, common.Errorf("共有の一覧を見る権限がありません: %s", server)
	default:
		return nil, common.Errorf("共有の一覧を取得できません: %s: %v", server, syscall.Errno(ret))
	}
	if buf == nil || read == 0 {
		return nil, nil
	}
	var entries []shareEntry
	for _, s := range unsafe.Slice((*shareInfo1)(unsafe.Pointer(buf)), read) {
		entries = append(entries, shareEntry{
			Name:   windows.UTF16PtrToString(s.Netname),
			Type:   s.Type,
			Remark: windows.UTF16PtrToString(s.Remark),
		})
	}
	return diskShares(entries), nil
}

// diskShares はフォルダの共有（隠し共有を除く）だけを名前順にして返す。
// print$ のように管理用の印（STYPE_SPECIAL）が無い隠し共有もあるので、エクスプローラーと同じく名前でも除く。
func diskShares(entries []shareEntry) []shareEntry {
	var list []shareEntry
	for _, e := range entries {
		if e.Type&stypeMask != stypeDiskTree || e.Type&stypeSpecial != 0 || e.Name == "" || hiddenShare(e.Name) {
			continue
		}
		list = append(list, e)
	}
	slices.SortFunc(list, func(a, b shareEntry) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return list
}
