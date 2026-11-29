package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

// エクスプローラーと同じファイル操作（IFileOperation）でコピー / 移動する。
// 進捗・同名ファイルの確認（置き換え / スキップ）・エラーはエクスプローラーと同じダイアログで表示され、
// 元に戻す（Ctrl+Z）にも残る。進み具合の通知（IFileOperationProgressSink、sink.go）を受け取り、
// 渡した項目ごとに「できた / スキップ / 失敗」を数える。

// 終了コード: 0 = 完了 / 1 = 失敗 / 4 = 途中で取り消された / 5 = 対象が無い
const (
	opDone    = 0
	opFailed  = 1
	opAborted = 4
	opNothing = 5
)

// FOF_SILENT 等は externalFlags（テスト用）で渡す。
const (
	FOFSilent            uint32 = 0x4
	fofRenameOnCollision uint32 = 0x8
	fofAllowUndo         uint32 = 0x40
	fofNoConfirmMkdir    uint32 = 0x200
	FOFNoErrorUI         uint32 = 0x400
	fofxAddUndoRecord    uint32 = 0x20000000
)

const (
	noError          = 0
	clsctxAll        = 0x17
	sigdnFilesysPath = 0x80058000
)

var (
	eUserCancelledU        uint32 = 0x80270000 // COPYENGINE_E_USER_CANCELLED
	eUserCancelled                = int32(eUserCancelledU)
	hresultErrorCancelledU uint32 = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)
	hresultErrorCancelled         = int32(hresultErrorCancelledU)

	clsidFileOperation = interop.GUID("{3AD05575-8857-4850-9277-11B85BDB8E09}")
	iidIFileOperation  = interop.GUID("{947AAB5F-0A5C-4C13-B4D6-4BF7836FC9F8}")
	iidIShellItem      = interop.GUID("{43826D1E-E718-42EE-BC55-A1E261C37BFE}")

	ole32 = interop.Ole32

	procCoCreateInstance            = ole32.NewProc("CoCreateInstance")
	procSHCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")
)

// OpResult はコピー / 移動の結果。件数は渡した項目（フォルダならフォルダ 1 つ）を単位に数える。
type OpResult struct {
	Code      int
	Succeeded int
	Skipped   int
	Errors    int
}

// Counts は標準出力に書く形（"できた件数 スキップした件数 失敗した件数"）。
func (r OpResult) Counts() string {
	return fmt.Sprintf("%d %d %d", r.Succeeded, r.Skipped, r.Errors)
}

// Transfer は --transfer copy|move <コピー先> <パス...>: 反対ペインへのコピー / 移動（F5 / F6）。
// 実行したら（取り消された場合も）"できた件数 スキップした件数 失敗した件数" を標準出力に書く。
func Transfer(args []string) int {
	if len(args) < 3 || (args[0] != "copy" && args[0] != "move") {
		return writeCommandErr(common.Errorf("使い方: --transfer copy|move <コピー先> <パス...>"))
	}
	result := Execute(args[0] == "move", args[1], args[2:], 0)
	if result.Code == opDone || result.Code == opAborted {
		fmt.Fprint(os.Stdout, result.Counts())
	}
	return result.Code
}

// Paste は --paste <貼り付け先>: クリップボードのファイル（エクスプローラーでコピー / 切り取りしたもの）を貼り付ける。
// 実行したら（取り消された場合も）"copy|move できた件数 スキップした件数 失敗した件数" を標準出力に書く。
func Paste(args []string) int {
	if len(args) != 1 {
		return writeCommandErr(common.Errorf("使い方: --paste <貼り付け先>"))
	}
	files, move, sequence, err := readClipboardFiles()
	if err != nil {
		return writeCommandErr(err)
	}
	if len(files) == 0 {
		writeErr(common.Errorf("クリップボードにファイルがありません"))
		return opNothing
	}
	result := Execute(move, args[0], files, 0)
	if result.Code == opDone || result.Code == opAborted {
		// 切り取ったものは貼り付けた後には残っていないので、エクスプローラーと同じくクリップボードから消す
		if move && shouldClearClipboard(result, len(files)) {
			clearClipboard(sequence)
		}
		verb := "copy"
		if move {
			verb = "move"
		}
		fmt.Fprintf(os.Stdout, "%s %s", verb, result.Counts())
	}
	return result.Code
}

// shouldClearClipboard は切り取ったものを貼り付けた後に、クリップボードを消すか（全件を移動できたときだけ）。
func shouldClearClipboard(result OpResult, count int) bool {
	return result.Code == opDone && count > 0 && result.Succeeded == count && result.Skipped == 0 && result.Errors == 0
}

// Execute は paths を dest へコピー / 移動する。extraFlags はテスト用（ダイアログを出さない FOFSilent など）。
// エラーの説明は標準エラー出力に書く。
func Execute(move bool, dest string, paths []string, extraFlags uint32) OpResult {
	dst, err := filepath.Abs(dest)
	if err != nil || !isDir(dst) {
		writeErr(common.Errorf("コピー先のフォルダがありません: %s", dst))
		return OpResult{Code: opFailed}
	}

	var fullPaths []string
	for _, p := range paths {
		if full, err := filepath.Abs(p); err == nil {
			fullPaths = append(fullPaths, full)
		}
	}
	var sources []string
	for _, p := range fullPaths {
		if isDir(p) || fileExists(p) {
			sources = append(sources, p)
		}
	}
	missing := len(fullPaths) - len(sources)

	var sameDir, rest []string
	for _, p := range sources {
		if isIn(p, dst) {
			sameDir = append(sameDir, p)
		} else {
			rest = append(rest, p)
		}
	}
	if move {
		sources = rest
	}
	if len(sources) == 0 {
		if move && len(sameDir) > 0 {
			// 全件が反対側のフォルダに既にある（移動は対象にしない）。件数が分かるよう別のメッセージにする
			writeErr(common.Errorf("%d 件は反対側に既にあるため、移動しません", len(sameDir)))
			return OpResult{Code: opNothing, Skipped: len(sameDir), Errors: missing}
		}
		writeErr(common.Errorf("コピー / 移動できるファイルがありません"))
		return OpResult{Code: opNothing, Errors: missing}
	}

	// 同じフォルダへのコピーだけを別の操作に分け、別名にする。
	var groups [][]string
	if !move && len(sameDir) > 0 {
		groups = [][]string{rest, sameDir}
	} else {
		groups = [][]string{sources}
	}

	total := OpResult{Code: opDone, Errors: missing}
	if move {
		total.Skipped = len(sameDir)
	}
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		flags := fofAllowUndo | fofNoConfirmMkdir | fofxAddUndoRecord | extraFlags
		if !move && isIn(group[0], dst) {
			flags |= fofRenameOnCollision
		}
		batch := executeBatch(move, dst, group, flags)
		next, stop := addResults(total, batch, len(group))
		total = next
		if stop {
			break
		}
	}
	return total
}

// addResults は分けて行った操作の結果を足し合わせる。count は今回の操作に渡した項目の数。
// 先の操作でできたものがあるのに後の操作が失敗したときは、全体を失敗にせず、今回の項目を失敗の件数に数えて続ける
// （失敗にすると件数を返さず、できたものがあっても「できません」とだけ表示されるため）。
// 戻り値の stop が true なら、残りの操作は行わない。
func addResults(total, batch OpResult, count int) (sum OpResult, stop bool) {
	sum = OpResult{
		Code:      total.Code,
		Succeeded: total.Succeeded + batch.Succeeded,
		Skipped:   total.Skipped + batch.Skipped,
		Errors:    total.Errors + batch.Errors,
	}
	if batch.Code == opDone {
		return sum, false
	}
	if batch.Code == opFailed && total.Succeeded > 0 {
		uncounted := count - batch.Succeeded - batch.Skipped - batch.Errors
		if uncounted < 0 {
			uncounted = 0
		}
		sum.Errors += uncounted
		return sum, false
	}
	sum.Code = batch.Code
	return sum, true
}

func executeBatch(move bool, dst string, sources []string, flags uint32) OpResult {
	defer interop.OleSession()()

	owner, cleanupOwner, err := interop.NewOwnerWindow()
	if err != nil {
		return failWith(err)
	}
	defer cleanupOwner()

	sinkBegin(sources)
	defer sinkEnd()

	op, cleanup, err := prepareFileOperation(owner, dst, sources, move, flags)
	if err != nil {
		return failWith(err)
	}
	defer cleanup()

	return performFileOperation(op, owner, move, dst, sources)
}

// failWith はエラーを標準エラー出力に書き、失敗の OpResult を返す。
func failWith(err error) OpResult {
	writeErr(err)
	return OpResult{Code: opFailed}
}

// prepareFileOperation は IFileOperation を作り、送り先・各ソースのシェルアイテムを積む。
// 戻り値の cleanup は、使い終わったら必ず呼ぶ（積んだアイテムと op を解放する）。失敗したときは
// ここまでに確保したものをすでに解放済みなので、呼び出し側はあらためて cleanup を呼ばなくてよい。
func prepareFileOperation(owner uintptr, dst string, sources []string, move bool, flags uint32) (op unsafe.Pointer, cleanup func(), err error) {
	var items []unsafe.Pointer
	var destItem unsafe.Pointer
	cleanup = func() {
		for _, item := range items {
			interop.Release(item)
		}
		if destItem != nil {
			interop.Release(destItem)
		}
		if op != nil {
			interop.Release(op)
		}
	}
	fail := func(err error) (unsafe.Pointer, func(), error) {
		cleanup()
		return nil, nil, err
	}

	clsid := clsidFileOperation
	iid := iidIFileOperation
	var hr int32
	op, hr = coCreateInstance(&clsid, &iid)
	if err := interop.Check(hr); err != nil {
		return fail(err)
	}
	if err := interop.Check(fileOperationSetOperationFlags(op, flags)); err != nil {
		return fail(err)
	}
	if err := interop.Check(fileOperationSetOwnerWindow(op, owner)); err != nil {
		return fail(err)
	}
	_, hr = fileOperationAdvise(op, ensureSinkPointer())
	if err := interop.Check(hr); err != nil {
		return fail(err)
	}

	destItem, err = shellItem(dst)
	if err != nil {
		return fail(err)
	}
	for _, s := range sources {
		item, err := shellItem(s)
		if err != nil {
			return fail(err)
		}
		items = append(items, item)
		var opHr int32
		if move {
			opHr = fileOperationMoveItem(op, item, destItem)
		} else {
			opHr = fileOperationCopyItem(op, item, destItem)
		}
		if err := interop.Check(opHr); err != nil {
			return fail(err)
		}
	}
	return op, cleanup, nil
}

// performFileOperation は実際にコピー / 移動を実行し、中止・失敗・完了の結果を解釈する。
func performFileOperation(op unsafe.Pointer, owner uintptr, move bool, dst string, sources []string) OpResult {
	// ダイアログを WezTerm のウィンドウの中央に、前面に出す
	previous := interop.GetForegroundWindow()
	interop.CenterOn(owner, previous)
	interop.ForceForeground(owner, previous)
	performHr := fileOperationPerformOperations(op)
	aborted, _ := fileOperationGetAnyOperationsAborted(op)
	interop.SetForegroundWindow(previous)

	succeeded, skipped, errors := sinkSucceeded, sinkSkipped, sinkErrors
	common.Write(fmt.Sprintf("fileop: %s %d -> %s hr=0x%08X aborted=%d succeeded=%d skipped=%d errors=%d",
		opVerb(move), len(sources), dst, uint32(performHr), aborted, succeeded, skipped, errors))

	if aborted != 0 || performHr == eUserCancelled || performHr == hresultErrorCancelled {
		return OpResult{Code: opAborted, Succeeded: succeeded, Skipped: skipped, Errors: errors}
	}
	if performHr < 0 && succeeded == 0 && skipped == 0 {
		// 失敗の内容はエクスプローラーのダイアログで表示済み
		writeErr(common.Errorf("コピー / 移動に失敗しました (0x%08X)", uint32(performHr)))
		return OpResult{Code: opFailed, Succeeded: succeeded, Skipped: skipped, Errors: errors}
	}
	return OpResult{Code: opDone, Succeeded: succeeded, Skipped: skipped, Errors: errors}
}

func opVerb(move bool) string {
	if move {
		return "move"
	}
	return "copy"
}

func isIn(path, dir string) bool {
	return common.SameDir(filepath.Dir(path), dir)
}

func shellItem(path string) (unsafe.Pointer, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var item unsafe.Pointer
	iid := iidIShellItem
	r, _, _ := procSHCreateItemFromParsingName.Call(
		uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&item)),
	)
	if hr := int32(r); hr < 0 {
		return nil, fmt.Errorf("パスを解決できません: %s (0x%08X)", path, uint32(hr))
	}
	return item, nil
}

func coCreateInstance(clsid, iid *windows.GUID) (unsafe.Pointer, int32) {
	var out unsafe.Pointer
	r, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(clsid)),
		0,
		clsctxAll,
		uintptr(unsafe.Pointer(iid)),
		uintptr(unsafe.Pointer(&out)),
	)
	return out, int32(r)
}

// IFileOperation: Advise (3), SetOperationFlags (5), SetOwnerWindow (9), MoveItem (14), CopyItem (16),
// PerformOperations (21), GetAnyOperationsAborted (22)

func fileOperationAdvise(op, sink unsafe.Pointer) (cookie uint32, hr int32) {
	hr = interop.HRESULT(op, 3, uintptr(sink), uintptr(unsafe.Pointer(&cookie)))
	return cookie, hr
}

func fileOperationSetOperationFlags(op unsafe.Pointer, flags uint32) int32 {
	return interop.HRESULT(op, 5, uintptr(flags))
}

func fileOperationSetOwnerWindow(op unsafe.Pointer, hwnd uintptr) int32 {
	return interop.HRESULT(op, 9, hwnd)
}

func fileOperationMoveItem(op, item, dest unsafe.Pointer) int32 {
	return interop.HRESULT(op, 14, uintptr(item), uintptr(dest), 0, 0)
}

func fileOperationCopyItem(op, item, dest unsafe.Pointer) int32 {
	return interop.HRESULT(op, 16, uintptr(item), uintptr(dest), 0, 0)
}

func fileOperationPerformOperations(op unsafe.Pointer) int32 {
	return interop.HRESULT(op, 21)
}

func fileOperationGetAnyOperationsAborted(op unsafe.Pointer) (aborted int32, hr int32) {
	hr = interop.HRESULT(op, 22, uintptr(unsafe.Pointer(&aborted)))
	return aborted, hr
}
