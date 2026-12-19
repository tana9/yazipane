package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
	"unsafe"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

// ファイルをほかのアプリへ渡す（エクスプローラーと同じ IDataObject を使う）。
// - クリップボードへコピー（貼り付け先で Ctrl+V）
// - ドラッグ&ドロップ（yazi でドラッグを始めたときに呼ばれ、Windows 標準のドラッグを開始する）

const (
	dragDropSDrop = 0x40100
	vkLButton     = 0x01

	gmemMoveable = 0x2
	gmemZeroInit = 0x40
)

var (
	iidIDataObject = interop.GUID("{0000010E-0000-0000-C000-000000000046}")

	procSHDoDragDrop     = shell32.NewProc("SHDoDragDrop")
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
)

// ClipboardCopy は --clipboard: ファイルをクリップボードにコピーする
// （エクスプローラーの「コピー」と同じく CF_HDROP + Preferred DropEffect）。成功したら件数を標準出力に書く。
func ClipboardCopy(paths []string) int {
	return putOnClipboard(paths, false)
}

// ClipboardCut は --clipboard-cut: ファイルをクリップボードに切り取りとして置く。
func ClipboardCut(paths []string) int {
	return putOnClipboard(paths, true)
}

func putOnClipboard(paths []string, move bool) int {
	files := resolveClipboardFiles(paths)
	if len(files) == 0 {
		return writeCommandErr(common.Errorf("コピーできるファイルがありません"))
	}

	hDrop, err := newDropFilesMemory(files)
	if err != nil {
		return writeCommandErr(err)
	}
	// SetClipboardData が成功したら hDrop を 0 にする（所有権がクリップボードに移るため）。
	defer func() { freeGlobal(hDrop) }()

	effect := uint32(dropEffectCopy)
	if move {
		effect = dropEffectMove
	}
	hEffect, err := newDropEffectMemory(effect)
	if err != nil {
		return writeCommandErr(err)
	}
	defer func() { freeGlobal(hEffect) }()

	// 持ち主のウィンドウを作ってからクリップボードを閉じるまで、同じスレッドで行う必要がある（Go は途中でスレッドを移すことがある）
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	owner, err := interop.CreateOwnerWindow()
	if err != nil {
		return writeCommandErr(common.Errorf("クリップボード用ウィンドウを作成できません: %s", err.Error()))
	}
	defer interop.DestroyWindow(owner)

	if !openClipboard(owner) {
		return writeCommandErr(common.Errorf("クリップボードを開けません（ほかのアプリが使用中です）"))
	}
	defer procCloseClipboard.Call()

	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		return writeCommandErr(common.Errorf("クリップボードを消去できません"))
	}
	// 成功するとメモリの所有権はクリップボードに移るので、以降は自分で解放しない
	if r, _, _ := procSetClipboardData.Call(cfHDROP, hDrop); r == 0 {
		return writeCommandErr(common.Errorf("ファイルをクリップボードにコピーできません"))
	}
	hDrop = 0

	fmtID, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(preferredDropEffect)))
	setOK := fmtID != 0
	if setOK {
		r, _, _ := procSetClipboardData.Call(fmtID, hEffect)
		setOK = r != 0
	}
	if setOK {
		hEffect = 0
	} else if move {
		procEmptyClipboard.Call()
		return writeCommandErr(common.Errorf("切り取り情報をクリップボードに設定できません"))
	}

	common.Write(fmt.Sprintf("clipboard: %d file(s)", len(files)))
	fmt.Fprint(os.Stdout, len(files))
	return 0
}

// resolveClipboardFiles は、存在するファイル・フォルダだけを絶対パスにして返す。
func resolveClipboardFiles(paths []string) []string {
	var files []string
	for _, raw := range paths {
		full, err := filepath.Abs(raw)
		if err != nil {
			continue
		}
		if isDir(full) || fileExists(full) {
			files = append(files, full)
		}
	}
	return files
}

// newDropFilesMemory は DROPFILES（CF_HDROP）用の共有メモリを確保し、ファイル一覧を書き込む。
func newDropFilesMemory(files []string) (uintptr, error) {
	// DROPFILES（20 バイト）の後に、NUL 区切り・末尾が二重 NUL の UTF-16 のパス一覧。
	// シェルのデータオブジェクトは CF_HDROP をその場で作るため、プロセス終了後も残るよう自分で組み立てる。
	list := strings.Join(files, "\x00") + "\x00\x00"
	listUTF16 := utf16.Encode([]rune(list))

	h, p, err := allocLocked(20 + len(listUTF16)*2)
	if err != nil {
		return 0, err
	}
	// DROPFILES 構造体: pFiles=20（パス一覧の開始位置）, fWide=1（UTF-16）
	*(*uint32)(unsafe.Pointer(p)) = 20
	*(*int32)(unsafe.Pointer(p + 16)) = 1
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(p+20)), len(listUTF16))
	copy(dst, listUTF16)
	procGlobalUnlock.Call(h)
	return h, nil
}

// newDropEffectMemory は Preferred DropEffect 用の共有メモリを確保し、effect を書き込む。
func newDropEffectMemory(effect uint32) (uintptr, error) {
	h, p, err := allocLocked(4)
	if err != nil {
		return 0, err
	}
	*(*uint32)(unsafe.Pointer(p)) = effect
	procGlobalUnlock.Call(h)
	return h, nil
}

// allocLocked は GlobalAlloc してロックする。失敗したら確保した分を解放してエラーを返す。
func allocLocked(size int) (h, p uintptr, err error) {
	h, _, _ = procGlobalAlloc.Call(gmemMoveable|gmemZeroInit, uintptr(size))
	if h == 0 {
		return 0, 0, common.Errorf("メモリを確保できません")
	}
	p, _, _ = procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return 0, 0, common.Errorf("メモリを確保できません")
	}
	return h, p, nil
}

func freeGlobal(h uintptr) {
	if h != 0 {
		procGlobalFree.Call(h)
	}
}

// Drag は --drag: ドラッグを開始する。マウスの左ボタンが押されている間に呼ばれる前提で、
// 離された位置のアプリにファイルを渡す。移動は許可しない（エクスプローラーの同じドライブに落とすと
// 既定が「移動」になり、意図せず移動してしまうため）。
// 終了コード: 0 = ドロップされた / 1 = エラー / 3 = 既にボタンが離されていた / 4 = キャンセル
func Drag(paths []string) int {
	endOLE, err := interop.OleSession()
	if err != nil {
		return writeCommandErr(err)
	}
	defer endOLE()

	items, err := interop.ParseShellItems(paths)
	if err != nil {
		return writeCommandErr(err)
	}
	defer items.Dispose()

	// 起動までの間にボタンが離されていたら何もしない
	if !leftButtonDown() {
		writeErr(common.Errorf("ドラッグ開始前にマウスのボタンが離されました"))
		return 3
	}

	hwnd, cleanupWindow, err := interop.NewOwnerWindow()
	if err != nil {
		return writeCommandErr(err)
	}
	defer cleanupWindow()

	obj, err := items.GetUIObject(hwnd, iidIDataObject)
	if err != nil {
		return writeCommandErr(err)
	}
	defer interop.Release(obj)

	// マウスは WezTerm が握っているので、WezTerm のスレッドと入力状態を共有してからドラッグを始める
	fg := interop.GetForegroundWindow()
	me := interop.GetCurrentThreadId()
	var fgThread uint32
	if fg != 0 {
		fgThread, _ = interop.GetWindowThreadProcessId(fg)
	}
	attached := fgThread != 0 && fgThread != me && interop.AttachThreadInput(me, fgThread, true)

	var effect uint32
	hr := shDoDragDrop(hwnd, obj, &effect)

	if attached {
		interop.AttachThreadInput(me, fgThread, false)
	}

	common.Write(fmt.Sprintf("drag: hr=0x%08X effect=%d", uint32(hr), effect))
	result, code, err := dragResult(hr, effect)
	if err != nil {
		return writeCommandErr(err)
	}
	fmt.Fprint(os.Stdout, result)
	return code
}

func dragResult(hr int32, effect uint32) (string, int, error) {
	switch {
	case hr < 0:
		return "", 1, common.Errorf("ドラッグに失敗しました (0x%08X)", uint32(hr))
	case hr != dragDropSDrop:
		return "", 4, nil
	case effect&dropEffectLink != 0:
		return "link", 0, nil
	case effect&dropEffectCopy != 0:
		return "copy", 0, nil
	case effect&dropEffectMove != 0:
		return "", 1, common.Errorf("許可していない移動がドロップ先から返されました")
	default:
		return "", 4, nil
	}
}

func leftButtonDown() bool {
	r, _, _ := procGetAsyncKeyState.Call(vkLButton)
	return int32(int16(r))&0x8000 != 0
}

func shDoDragDrop(hwnd uintptr, dataObject unsafe.Pointer, effect *uint32) int32 {
	r, _, _ := procSHDoDragDrop.Call(hwnd, uintptr(dataObject), 0, dropEffectCopy|dropEffectLink, uintptr(unsafe.Pointer(effect)))
	return int32(r)
}
