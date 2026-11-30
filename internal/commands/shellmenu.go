package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

// エクスプローラーと同じ右クリックメニュー（IContextMenu）をマウス位置に表示する。
// 先頭に yazipane 独自の項目を追加し、それが選ばれた場合は動作名を標準出力に書く（yazi 側のプラグインが実行する）。

type customMenuItem struct {
	ID     uint32
	Label  string
	Action string
}

// yazipane 独自の項目（id, 表示名, 標準出力に書く動作名）
var customMenuItems = []customMenuItem{
	{1, "反対ペインへコピー\tF5", "copy"},
	{2, "反対ペインへ移動\tF6", "move"},
	{3, "パスをコピー", "copypath"},
}

// シェルの verb → yazi に任せる動作名（「名前の変更」はエクスプローラーのビュー以外では何も起きない）
var yaziHandledVerbs = map[string]string{
	"rename": "rename",
}

const (
	shellIDFirst = 100
	shellIDLast  = 0x7FFF

	mfString    = 0x0
	mfSeparator = 0x800

	cmfNormal        = 0x0
	cmfExtendedVerbs = 0x100

	tpmReturnCmd   = 0x100
	tpmRightButton = 0x2

	cmicMaskUnicode     = 0x4000
	cmicMaskPtInvoke    = 0x20000000
	cmicMaskShiftDown   = 0x10000000
	cmicMaskControlDown = 0x40000000

	swShowNormal = 1
	vkShift      = 0x10
	vkControl    = 0x11

	wmNull          = 0x0
	wmDrawItem      = 0x2B
	wmMeasureItem   = 0x2C
	wmInitMenuPopup = 0x117
	wmMenuChar      = 0x120

	pmRemove   = 0x1
	qsAllInput = 0x4FF
)

var (
	iidIContextMenu  = interop.GUID("{000214E4-0000-0000-C000-000000000046}")
	iidIContextMenu2 = interop.GUID("{000214F4-0000-0000-C000-000000000046}")
	iidIContextMenu3 = interop.GUID("{BCFCE0A0-EC17-11D0-8D10-00A0C90F2719}")

	// サブメニュー（送る、プログラムから開く など）の描画のため、OwnerWindow の WndProc から参照される。
	menuCm2 unsafe.Pointer
	menuCm3 unsafe.Pointer

	procCreatePopupMenu           = user32.NewProc("CreatePopupMenu")
	procDestroyMenu               = user32.NewProc("DestroyMenu")
	procAppendMenuW               = user32.NewProc("AppendMenuW")
	procGetMenuItemCount          = user32.NewProc("GetMenuItemCount")
	procTrackPopupMenuEx          = user32.NewProc("TrackPopupMenuEx")
	procGetCursorPos              = user32.NewProc("GetCursorPos")
	procGetKeyState               = user32.NewProc("GetKeyState")
	procPostMessageW              = user32.NewProc("PostMessageW")
	procPeekMessageW              = user32.NewProc("PeekMessageW")
	procTranslateMessage          = user32.NewProc("TranslateMessage")
	procDispatchMessageW          = user32.NewProc("DispatchMessageW")
	procMsgWaitForMultipleObjects = user32.NewProc("MsgWaitForMultipleObjects")
	procGetClientRect             = user32.NewProc("GetClientRect")
	procClientToScreen            = user32.NewProc("ClientToScreen")
)

type cmInvokeCommandInfoEx struct {
	cbSize        uint32
	fMask         uint32
	hwnd          uintptr
	lpVerb        uintptr
	lpParameters  uintptr
	lpDirectory   uintptr
	nShow         int32
	dwHotKey      uint32
	hIcon         uintptr
	lpTitle       uintptr
	lpVerbW       uintptr
	lpParametersW uintptr
	lpDirectoryW  *uint16
	lpTitleW      uintptr
	ptInvoke      interop.POINT
}

type winMSG struct {
	hwnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	pt       interop.POINT
	lPrivate uint32
}

// ContextMenu は --context-menu [--at <列> <行>] <パス...>: エクスプローラーと同じ右クリックメニュー
// （IContextMenu）を表示する。--at が無ければマウス位置、あれば WezTerm のそのセル位置（キー操作用）に出す。
// 先頭に yazipane 独自の項目を追加し、それが選ばれた場合は動作名を標準出力に書く。
func ContextMenu(args []string) int {
	atCol, atRow, haveAt, paths := parseAtArg(args)
	if len(paths) == 0 {
		writeErr(common.Errorf("パスが指定されていません"))
		return 2
	}

	endOLE, err := interop.OleSession()
	if err != nil {
		return writeCommandErr(err)
	}
	defer endOLE()

	// 最初のパスの親フォルダを基準にし、同じフォルダにあるものだけを対象にする
	items, err := interop.ParseShellItems(paths)
	if err != nil {
		return writeCommandErr(err)
	}
	defer items.Dispose()

	hwnd, cleanupWindow, err := interop.NewOwnerWindow()
	if err != nil {
		return writeCommandErr(err)
	}
	defer cleanupWindow()

	cm, hmenu, cleanup, err := buildMenu(items, hwnd)
	if err != nil {
		return writeCommandErr(err)
	}
	defer cleanup()

	pt := getCursorPos()
	if haveAt {
		if sp, ok := screenPointForCell(atCol, atRow); ok {
			pt = sp
		}
	}
	// メニューの外をクリックしたときに閉じるには、オーナーウィンドウが前面である必要がある
	previous := interop.GetForegroundWindow()
	interop.ForceForeground(hwnd, previous)

	cmdPtr, _, _ := procTrackPopupMenuEx.Call(hmenu, tpmReturnCmd|tpmRightButton, uintptr(pt.X), uintptr(pt.Y), hwnd, 0)
	cmd := uint32(cmdPtr)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)

	verbLog := ""
	if cmd >= shellIDFirst {
		v, _ := getVerb(cm, cmd-shellIDFirst)
		verbLog = " verb=" + v
	}
	common.Write(fmt.Sprintf("menu: items=%d cmd=%d%s", items.Count(), cmd, verbLog))

	return handleSelection(cm, hwnd, cmd, items.ParentDir, pt, previous)
}

// parseAtArg は引数先頭の "--at <列> <行>" を読み（解釈できなければ無視し）、残りをパス一覧として返す。
func parseAtArg(args []string) (col, row int, haveAt bool, paths []string) {
	if len(args) >= 3 && args[0] == "--at" {
		c, errCol := strconv.Atoi(args[1])
		r, errRow := strconv.Atoi(args[2])
		if errCol == nil && errRow == nil {
			col, row, haveAt = c, r, true
		}
		args = args[3:]
	}
	return col, row, haveAt, args
}

// buildMenu は対象の IContextMenu を取得し、yazipane 独自の項目を足した hmenu を組み立てる。
// 戻り値の cleanup は、使い終わったら必ず呼ぶ（hmenu の破棄、サブメニュー描画用インターフェースと cm の解放を行う。
// 元の defer と同じ順序で後始末する）。
func buildMenu(items *interop.ShellItems, hwnd uintptr) (cm unsafe.Pointer, hmenu uintptr, cleanup func(), err error) {
	cm, err = items.GetUIObject(hwnd, iidIContextMenu)
	if err != nil {
		return nil, 0, nil, err
	}

	// サブメニュー（送る、プログラムから開く など）の描画に必要
	iid3 := iidIContextMenu3
	iid2 := iidIContextMenu2
	if tmp, err := interop.QueryInterface(cm, &iid3); err == nil {
		menuCm3 = tmp
	} else if tmp, err := interop.QueryInterface(cm, &iid2); err == nil {
		menuCm2 = tmp
	}
	interop.MenuMessageHandler = handleMenuMessage

	hmenu, _, _ = procCreatePopupMenu.Call()
	cleanup = func() {
		if hmenu != 0 {
			procDestroyMenu.Call(hmenu)
		}
		interop.MenuMessageHandler = nil
		if menuCm3 != nil {
			interop.Release(menuCm3)
			menuCm3 = nil
		}
		if menuCm2 != nil {
			interop.Release(menuCm2)
			menuCm2 = nil
		}
		interop.Release(cm)
	}
	if hmenu == 0 {
		cleanup()
		return nil, 0, nil, common.Errorf("メニューを作成できません")
	}

	for _, item := range customMenuItems {
		label, _ := windows.UTF16PtrFromString(item.Label)
		procAppendMenuW.Call(hmenu, mfString, uintptr(item.ID), uintptr(unsafe.Pointer(label)))
	}
	procAppendMenuW.Call(hmenu, mfSeparator, 0, 0)

	flags := uint32(cmfNormal)
	if keyDown(vkShift) {
		flags |= cmfExtendedVerbs
	}
	count, _, _ := procGetMenuItemCount.Call(hmenu)
	if err := interop.Check(contextMenuQueryContextMenu(cm, hmenu, uint32(count), shellIDFirst, shellIDLast, flags)); err != nil {
		cleanup()
		return nil, 0, nil, err
	}
	return cm, hmenu, cleanup, nil
}

// handleSelection は TrackPopupMenuEx が返した選択結果を処理する。
// yazipane 独自の項目・yazi に任せる verb・実際のシェルコマンドの実行、の 3 通りに分かれる。
func handleSelection(cm unsafe.Pointer, hwnd uintptr, cmd uint32, parentDir string, pt interop.POINT, previous uintptr) int {
	// どの結果でも最後に前面ウィンドウ（WezTerm）を戻す。実際のシェルコマンドでプロパティ等のダイアログが
	// 開いた場合は、それが閉じて waitForOwnWindows が戻ってから戻す（ダイアログ表示中に奪わないため）。
	defer interop.SetForegroundWindow(previous)

	if cmd == 0 {
		return 0
	}

	for _, item := range customMenuItems {
		if item.ID == cmd {
			fmt.Fprint(os.Stdout, item.Action)
			return 0
		}
	}

	if cmd >= shellIDFirst {
		verb, _ := getVerb(cm, cmd-shellIDFirst)
		// エクスプローラーの外では動かない項目は yazi 側で処理する
		if yaziAction, ok := yaziHandledVerbs[strings.ToLower(verb)]; ok {
			fmt.Fprint(os.Stdout, yaziAction)
			return 0
		}
		if err := invokeCommand(cm, hwnd, cmd-shellIDFirst, parentDir, pt); err != nil {
			return writeCommandErr(err)
		}
		// プロパティ等のダイアログはこのプロセス内で動くので、閉じられるまで終了しない
		waitForOwnWindows(hwnd)
	}
	return 0
}

// getVerb はメニュー項目の正規の verb 名（"open"、"rename" など）。取れない項目は ("", false)。
func getVerb(cm unsafe.Pointer, offset uint32) (string, bool) {
	const gcsVerbW = 4
	buf := make([]uint16, 256)
	hr := contextMenuGetCommandString(cm, uintptr(offset), gcsVerbW, &buf[0], uint32(len(buf)))
	if hr < 0 {
		return "", false
	}
	return windows.UTF16PtrToString(&buf[0]), true
}

func invokeCommand(cm unsafe.Pointer, hwnd uintptr, verb uint32, dir string, pt interop.POINT) error {
	var dirBuf *uint16
	if dir != "" {
		if p, err := windows.UTF16PtrFromString(dir); err == nil {
			dirBuf = p
		}
	}
	info := cmInvokeCommandInfoEx{
		fMask:        cmicMaskUnicode | cmicMaskPtInvoke,
		hwnd:         hwnd,
		lpVerb:       uintptr(verb),
		lpVerbW:      uintptr(verb),
		lpDirectoryW: dirBuf,
		nShow:        swShowNormal,
		ptInvoke:     pt,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	if keyDown(vkControl) {
		info.fMask |= cmicMaskControlDown
	}
	if keyDown(vkShift) {
		info.fMask |= cmicMaskShiftDown
	}
	hr := contextMenuInvokeCommand(cm, &info)
	return interop.Check(hr)
}

// handleMenuMessage は OwnerWindow に届いたメッセージのうち、サブメニューの描画に必要なものをメニューに渡す。
func handleMenuMessage(msg, wParam, lParam uintptr) (uintptr, bool) {
	m := uint32(msg)
	if m != wmInitMenuPopup && m != wmDrawItem && m != wmMeasureItem && m != wmMenuChar {
		return 0, false
	}
	if menuCm3 != nil {
		var result uintptr
		if contextMenu3HandleMenuMsg2(menuCm3, m, wParam, lParam, &result) >= 0 {
			return result, true
		}
	} else if menuCm2 != nil && m != wmMenuChar {
		if contextMenu2HandleMenuMsg(menuCm2, m, wParam, lParam) >= 0 {
			if m == wmInitMenuPopup {
				return 0, true
			}
			return 1, true
		}
	}
	return 0, false
}

// ---- 実行後の待機 ----

var (
	waitIgnoreHwnd   uintptr
	waitVisibleCount int
)

func waitForOwnWindows(owner uintptr) {
	waitIgnoreHwnd = owner
	pid := uint32(os.Getpid())
	start := time.Now()
	lastSeen := start
	var msg winMSG
	countCallback := windows.NewCallback(countOwnWindows)
	for {
		for peekMessage(&msg) {
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}

		waitVisibleCount = 0
		windows.EnumWindows(countCallback, unsafe.Pointer(uintptr(pid)))
		now := time.Now()
		if waitVisibleCount > 0 {
			lastSeen = now
		} else if now.Sub(lastSeen) > 1500*time.Millisecond {
			return
		}
		procMsgWaitForMultipleObjects.Call(0, 0, 0, 100, qsAllInput)
	}
}

func peekMessage(msg *winMSG) bool {
	r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(msg)), 0, 0, 0, pmRemove)
	return r != 0
}

func countOwnWindows(hwnd, lParam uintptr) uintptr {
	_, pid := interop.GetWindowThreadProcessId(hwnd)
	if pid == uint32(lParam) && hwnd != waitIgnoreHwnd && interop.IsWindowVisible(hwnd) {
		waitVisibleCount++
	}
	return 1
}

func getCursorPos() interop.POINT {
	var pt interop.POINT
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return pt
}

func keyDown(vk uintptr) bool {
	r, _, _ := procGetKeyState.Call(vk)
	return int32(int16(r))&0x8000 != 0
}

// ---- Shift+F10（キー操作）のメニュー位置: WezTerm のセル位置を画面座標に変換する ----
//
// wezterm.lua が定期的な確認（check）の中で、ペインごとの画面上の位置（セルの大きさ・左上の余白を含む）を
// %YAZIPANE_STATE_DIR%\pane-<yazi のクライアント ID>.txt に書き出している（変わったときだけ）。
// ここではそれを読むだけで、`wezterm cli` のようなプロセスは起動しない
// （起動のたびに増える上、ソケットに繋がらないと wezterm-mux-server を裏で起動してしまうことがある）。

// paneGeometry はペインの位置ファイルの中身（1 行、空白区切りの整数 8 個）。
type paneGeometry struct {
	Left, Top, Width, Height int32
	PixelWidth, PixelHeight  int32
	PaddingLeft, PaddingTop  int32
}

// parsePaneGeometry はペインの位置ファイルの中身を読む。壊れていれば ok=false。
func parsePaneGeometry(text string) (paneGeometry, bool) {
	nums, ok := common.ParseInt32Fields(text, 8)
	if !ok {
		return paneGeometry{}, false
	}
	g := paneGeometry{
		Left: nums[0], Top: nums[1], Width: nums[2], Height: nums[3],
		PixelWidth: nums[4], PixelHeight: nums[5], PaddingLeft: nums[6], PaddingTop: nums[7],
	}
	if g.Width <= 0 || g.Height <= 0 {
		return paneGeometry{}, false
	}
	return g, true
}

// screenPointForCell は、前面ウィンドウ（WezTerm と仮定）のクライアント領域を基準に、
// 今のペインの col 列・row 行（ペイン内の相対セル位置）を画面座標に変換する。
// 位置ファイルが無い・壊れている・col/row がペインの大きさに合わない等で分からなければ ok=false。
func screenPointForCell(col, row int) (interop.POINT, bool) {
	path := paneGeometryPath(os.Getenv("YAZIPANE_STATE_DIR"), os.Getenv("YAZIPANE_PANE_ID"))
	if path == "" {
		return interop.POINT{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return interop.POINT{}, false
	}
	pane, ok := parsePaneGeometry(strings.TrimSpace(string(data)))
	if !ok || col < 0 || row < 0 || col >= int(pane.Width) || row >= int(pane.Height) {
		return interop.POINT{}, false
	}

	hwnd := interop.GetForegroundWindow()
	if hwnd == 0 {
		return interop.POINT{}, false
	}
	var rect interop.RECT
	if r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); r == 0 {
		return interop.POINT{}, false
	}
	origin := interop.POINT{}
	if r, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin))); r == 0 {
		return interop.POINT{}, false
	}
	return cellToScreenPoint(origin, pane, col, row), true
}

func paneGeometryPath(stateDir, id string) string {
	if stateDir == "" || id == "" {
		return ""
	}
	for _, c := range id {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return filepath.Join(stateDir, "pane-"+id+".txt")
}

// cellToScreenPoint は、ペイン（左上の余白込みで原点 origin に置かれているもの）の col 列・row 行の
// 「すぐ下」の画面座標を求める（テストしやすいよう純粋な計算だけ切り出したもの）。
func cellToScreenPoint(origin interop.POINT, pane paneGeometry, col, row int) interop.POINT {
	cellW := float64(pane.PixelWidth) / float64(pane.Width)
	cellH := float64(pane.PixelHeight) / float64(pane.Height)
	x := origin.X + pane.PaddingLeft + int32(float64(pane.Left+int32(col))*cellW)
	y := origin.Y + pane.PaddingTop + int32(float64(pane.Top+int32(row)+1)*cellH)
	return interop.POINT{X: x, Y: y}
}

// ---- IContextMenu / IContextMenu2 / IContextMenu3（型付き API の補助） ----

// IContextMenu::QueryContextMenu (3), InvokeCommand (4), GetCommandString (5)
// IContextMenu2::HandleMenuMsg (6), IContextMenu3::HandleMenuMsg2 (7)

func contextMenuQueryContextMenu(cm unsafe.Pointer, hmenu uintptr, index, first, last, flags uint32) int32 {
	return int32((*win32.IContextMenu)(cm).QueryContextMenu(win32.HMENU(hmenu), index, first, last, flags))
}

func contextMenuInvokeCommand(cm unsafe.Pointer, info *cmInvokeCommandInfoEx) int32 {
	return int32((*win32.IContextMenu)(cm).InvokeCommand((*win32.CMINVOKECOMMANDINFO)(unsafe.Pointer(info))))
}

func contextMenuGetCommandString(cm unsafe.Pointer, idCmd uintptr, typ uint32, name *uint16, cch uint32) int32 {
	return int32((*win32.IContextMenu)(cm).GetCommandString(idCmd, typ, nil, (*byte)(unsafe.Pointer(name)), cch))
}

func contextMenu2HandleMenuMsg(cm2 unsafe.Pointer, msg uint32, w, l uintptr) int32 {
	return int32((*win32.IContextMenu2)(cm2).HandleMenuMsg(msg, w, l))
}

func contextMenu3HandleMenuMsg2(cm3 unsafe.Pointer, msg uint32, w, l uintptr, result *uintptr) int32 {
	return int32((*win32.IContextMenu3)(cm3).HandleMenuMsg2(msg, w, l, result))
}
