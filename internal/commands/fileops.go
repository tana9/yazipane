package commands

import (
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

// エクスプローラーと同じファイル操作（IFileOperation）でコピー / 移動する。
// 進捗・同名ファイルの確認（置き換え / スキップ）・エラーはエクスプローラーと同じダイアログで表示され、
// 元に戻す（Ctrl+Z）にも残る。進み具合の通知（IFileOperationProgressSink、sink.go）を受け取り、
// 渡した項目ごとに「できた / スキップ / 失敗」を数える。

// 終了コード: 0 = 完了 / 1 = 失敗 / 4 = 途中で取り消された / 5 = 対象が無い / 6 = 途中で失敗
const (
	opDone    = 0
	opFailed  = 1
	opAborted = 4
	opNothing = 5
	opPartial = 6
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

const noError = 0

var (
	eUserCancelledU        uint32 = 0x80270000 // COPYENGINE_E_USER_CANCELLED
	eUserCancelled                = int32(eUserCancelledU)
	hresultErrorCancelledU uint32 = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)
	hresultErrorCancelled         = int32(hresultErrorCancelledU)

	clsidFileOperation = interop.GUID("{3AD05575-8857-4850-9277-11B85BDB8E09}")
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
// 実行したら件数に続き、完了以外の項目を状態と UTF-8 パスの 16 進表現で標準出力に書く。
func Transfer(args []string) int {
	if len(args) < 3 || (args[0] != "copy" && args[0] != "move") {
		return writeCommandErr(common.Errorf("使い方: --transfer copy|move <コピー先> <パス...>"))
	}
	result, details := executeDetailed(args[0] == "move", args[1], args[2:], 0)
	if result.Code == opDone || result.Code == opAborted || result.Code == opPartial {
		fmt.Fprint(os.Stdout, result.Counts())
	}
	writeDetails(os.Stdout, details)
	return result.Code
}

// Paste は --paste <貼り付け先>: クリップボードのファイル（エクスプローラーでコピー / 切り取りしたもの）を貼り付ける。
// 実行したら copy|move と件数に続き、完了以外の項目を Transfer と同じ形式で標準出力に書く。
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
	result, details := executeDetailed(move, args[0], files, 0)
	if result.Code == opDone || result.Code == opAborted || result.Code == opPartial {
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
	writeDetails(os.Stdout, details)
	return result.Code
}

// shouldClearClipboard は切り取ったものを貼り付けた後に、クリップボードを消すか（全件を移動できたときだけ）。
func shouldClearClipboard(result OpResult, count int) bool {
	return result.Code == opDone && count > 0 && result.Succeeded == count && result.Skipped == 0 && result.Errors == 0
}

// Execute は paths を dest へコピー / 移動する。extraFlags はテスト用（ダイアログを出さない FOFSilent など）。
// エラーの説明は標準エラー出力に書く。
func Execute(move bool, dest string, paths []string, extraFlags uint32) OpResult {
	result, _ := executeDetailed(move, dest, paths, extraFlags)
	return result
}

type operationItem struct {
	Path  string
	State string
}

// writeDetails は完了以外の項目を 1 行ずつ（行頭の改行に続けて "状態 UTF-8 パスの 16 進表現"）w に書く。
func writeDetails(w io.Writer, items []operationItem) {
	for _, item := range items {
		if item.State != "done" {
			fmt.Fprintf(w, "\n%s %s", item.State, hex.EncodeToString([]byte(item.Path)))
		}
	}
}

func executeDetailed(move bool, dest string, paths []string, extraFlags uint32) (result OpResult, details []operationItem) {
	states := make(map[string]string, len(paths))
	for _, p := range paths {
		states[p] = "pending"
	}
	defer func() {
		for _, p := range paths {
			state := states[p]
			if full, err := filepath.Abs(p); err == nil {
				state = states[full]
			}
			details = append(details, operationItem{Path: p, State: state})
		}
	}()
	return executeWithStates(move, dest, paths, extraFlags, states), nil
}

func executeWithStates(move bool, dest string, paths []string, extraFlags uint32, states map[string]string) OpResult {
	plan, err := planFileOperation(move, dest, paths, states)
	if err != nil {
		writeErr(err)
		return plan.result
	}
	return executeFileOperation(plan, extraFlags, states)
}

type operationGroup struct {
	sources           []string
	renameOnCollision bool
}

type fileOperationPlan struct {
	destination string
	move        bool
	groups      []operationGroup
	result      OpResult
}

func planFileOperation(move bool, dest string, paths []string, states map[string]string) (fileOperationPlan, error) {
	dst, err := filepath.Abs(dest)
	if err != nil || !isDir(dst) {
		return fileOperationPlan{result: OpResult{Code: opFailed}}, common.Errorf("コピー先のフォルダがありません: %s", dst)
	}

	var fullPaths []string
	for _, p := range paths {
		if full, err := filepath.Abs(p); err == nil {
			fullPaths = append(fullPaths, full)
			if p != full {
				states[full] = states[p]
				delete(states, p)
			}
		} else {
			states[p] = "error"
		}
	}
	var sources []string
	for _, p := range fullPaths {
		if isDir(p) || fileExists(p) {
			sources = append(sources, p)
		} else {
			states[p] = "error"
		}
	}
	missing := len(paths) - len(sources)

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
		for _, p := range sameDir {
			states[p] = "skipped"
		}
	}
	if len(sources) == 0 {
		if move && len(sameDir) > 0 {
			// 全件が反対側のフォルダに既にある（移動は対象にしない）。件数が分かるよう別のメッセージにする
			return fileOperationPlan{result: OpResult{Code: opNothing, Skipped: len(sameDir), Errors: missing}},
				common.Errorf("%d 件は反対側に既にあるため、移動しません", len(sameDir))
		}
		return fileOperationPlan{result: OpResult{Code: opNothing, Errors: missing}},
			common.Errorf("コピー / 移動できるファイルがありません")
	}

	// 同じフォルダへのコピーだけを別の操作に分け、別名にする。
	var groups []operationGroup
	if !move && len(sameDir) > 0 {
		if len(rest) > 0 {
			groups = append(groups, operationGroup{sources: rest})
		}
		groups = append(groups, operationGroup{sources: sameDir, renameOnCollision: true})
	} else {
		groups = []operationGroup{{sources: sources}}
	}

	total := OpResult{Code: opDone, Errors: missing}
	if move {
		total.Skipped = len(sameDir)
	}
	return fileOperationPlan{destination: dst, move: move, groups: groups, result: total}, nil
}

func executeFileOperation(plan fileOperationPlan, extraFlags uint32, states map[string]string) OpResult {
	total := plan.result
	for i, group := range plan.groups {
		if len(group.sources) == 0 {
			continue
		}
		flags := fofAllowUndo | fofNoConfirmMkdir | fofxAddUndoRecord | extraFlags
		if group.renameOnCollision {
			flags |= fofRenameOnCollision
		}
		batch := executeBatch(plan.move, plan.destination, group.sources, flags, states)
		next, stop := addResults(total, batch, len(group.sources))
		total = next
		if stop {
			if total.Code == opPartial {
				for _, remaining := range plan.groups[i+1:] {
					total.Errors += len(remaining.sources)
				}
			}
			break
		}
	}
	return total
}

// addResults は分けて行った操作の結果を足し合わせる。count は今回の操作に渡した項目の数。
// 先の操作でできたものがあるのに後の操作が失敗したときは、途中失敗として件数を返す。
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
		sum.Code = opPartial
		return sum, true
	}
	sum.Code = batch.Code
	return sum, true
}

func executeBatch(move bool, dst string, sources []string, flags uint32, states map[string]string) OpResult {
	endOLE, err := interop.OleSession()
	if err != nil {
		return failWith(err)
	}
	defer endOLE()

	owner, cleanupOwner, err := interop.NewOwnerWindow()
	if err != nil {
		return failWith(err)
	}
	defer cleanupOwner()

	sinkBegin(sources)
	defer sinkEnd()
	keys := make([]string, len(sources))
	for i, p := range sources {
		keys[i] = strings.ToLower(normalizeForSink(p))
	}
	defer func() {
		for i, p := range sources {
			if status, ok := sinkOutcomes[keys[i]]; ok {
				states[p] = status
			}
		}
	}()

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
func prepareFileOperation(owner uintptr, dst string, sources []string, move bool, flags uint32) (op *win32.IFileOperation, cleanup func(), err error) {
	var items []*win32.IShellItem
	var destItem *win32.IShellItem
	cleanup = func() {
		for _, item := range items {
			item.Release()
		}
		if destItem != nil {
			destItem.Release()
		}
		if op != nil {
			op.Release()
		}
	}
	fail := func(err error) (*win32.IFileOperation, func(), error) {
		cleanup()
		return nil, nil, err
	}

	clsid := syscall.GUID(clsidFileOperation)
	hr := win32.CoCreateInstance(&clsid, nil, win32.CLSCTX_ALL, &win32.IID_IFileOperation, unsafe.Pointer(&op))
	if err := interop.Check(int32(hr)); err != nil {
		return fail(err)
	}
	if err := interop.Check(int32(op.SetOperationFlags(win32.FILEOPERATION_FLAGS(flags)))); err != nil {
		return fail(err)
	}
	if err := interop.Check(int32(op.SetOwnerWindow(win32.HWND(owner)))); err != nil {
		return fail(err)
	}
	var cookie uint32
	hr = op.Advise((*win32.IFileOperationProgressSink)(ensureSinkPointer()), &cookie)
	if err := interop.Check(int32(hr)); err != nil {
		return fail(err)
	}

	destItem, err = shellItem(dst)
	if err != nil {
		return fail(err)
	}
	resolver := shellItemResolver{}
	defer resolver.release()
	for _, s := range sources {
		item, err := resolver.resolve(s)
		if err != nil {
			return fail(err)
		}
		items = append(items, item)
		var opHr int32
		if move {
			opHr = int32(op.MoveItem(item, destItem, nil, nil))
		} else {
			opHr = int32(op.CopyItem(item, destItem, nil, nil))
		}
		if err := interop.Check(opHr); err != nil {
			return fail(err)
		}
	}
	return op, cleanup, nil
}

// performFileOperation は実際にコピー / 移動を実行し、中止・失敗・完了の結果を解釈する。
func performFileOperation(op *win32.IFileOperation, owner uintptr, move bool, dst string, sources []string) OpResult {
	// ダイアログを WezTerm のウィンドウの中央に、前面に出す
	previous := interop.GetForegroundWindow()
	interop.CenterOn(owner, previous)
	interop.ForceForeground(owner, previous)
	performHr := int32(op.PerformOperations())
	var aborted win32.BOOL
	op.GetAnyOperationsAborted(&aborted)
	interop.SetForegroundWindow(previous)

	succeeded, skipped, errors := sinkSucceeded, sinkSkipped, sinkErrors
	common.Write(fmt.Sprintf("fileop: %s %d -> %s hr=0x%08X aborted=%d succeeded=%d skipped=%d errors=%d",
		opVerb(move), len(sources), dst, uint32(performHr), aborted, succeeded, skipped, errors))

	result := operationResult(performHr, aborted != 0, len(sources), succeeded, skipped, errors)
	if result.Code == opFailed || result.Code == opPartial {
		// 失敗の内容はエクスプローラーのダイアログで表示済み
		writeErr(common.Errorf("コピー / 移動に失敗しました (0x%08X)", uint32(performHr)))
	}
	return result
}

func operationResult(hr int32, aborted bool, count, succeeded, skipped, errors int) OpResult {
	r := OpResult{Code: opDone, Succeeded: succeeded, Skipped: skipped, Errors: errors}
	if aborted || hr == eUserCancelled || hr == hresultErrorCancelled {
		r.Code = opAborted
	} else if hr < 0 {
		if succeeded == 0 && skipped == 0 {
			r.Code = opFailed
		} else {
			r.Code = opPartial
			if uncounted := count - succeeded - skipped - errors; uncounted > 0 {
				r.Errors += uncounted
			}
		}
	}
	return r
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

func shellItem(path string) (*win32.IShellItem, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var item *win32.IShellItem
	r := win32.SHCreateItemFromParsingName(p, nil, &win32.IID_IShellItem, unsafe.Pointer(&item))
	if hr := int32(r); hr < 0 {
		return nil, fmt.Errorf("パスを解決できません: %s (0x%08X)", path, uint32(hr))
	}
	return item, nil
}

// shellItemResolver は、同じフォルダの項目をまとめて IShellItem にする。フォルダのパス → その IShellItem。
// 1 件ずつフルパスで解決するとドライブからたどり直し、1 件に数ミリ秒かかる（数百件で数秒）ので、親フォルダを使い回す。
type shellItemResolver map[string]*win32.IShellItem

func (r shellItemResolver) resolve(path string) (*win32.IShellItem, error) {
	dir := filepath.Dir(path)
	if dir == path {
		return shellItem(path) // ドライブの直下など、親が無いもの
	}
	parent, ok := r[dir]
	if !ok {
		// 失敗しても nil のまま覚え、フルパスでの解決に任せる
		parent, _ = shellItem(dir)
		r[dir] = parent
	}
	if parent != nil {
		name, err := windows.UTF16PtrFromString(filepath.Base(path))
		if err != nil {
			return nil, err
		}
		var item *win32.IShellItem
		if hr := win32.SHCreateItemFromRelativeName(parent, name, nil, &win32.IID_IShellItem, unsafe.Pointer(&item)); int32(hr) >= 0 {
			return item, nil
		}
	}
	return shellItem(path)
}

func (r shellItemResolver) release() {
	for _, parent := range r {
		if parent != nil {
			parent.Release()
		}
	}
}
