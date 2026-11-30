package commands

import (
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

// IFileOperationProgressSink を自前の vtable で実装する（進み具合の通知）。
// 渡した項目（フォルダの中身ではなく）ごとに「できた / スキップ / 失敗」を数える。
// COM のオブジェクト = 先頭に vtable へのポインタを持つメモリで、プロセスの終了まで使い回す。

var (
	iidIFileOperationProgressSink = interop.GUID("{04B0F1A7-9490-44BC-96E1-4296A31252E2}")
	iidIUnknown                   = interop.GUID("{00000000-0000-0000-C000-000000000046}")

	eNoInterfaceU uint32 = 0x80004002
	eNoInterface         = int32(eNoInterfaceU)
)

var (
	sinkSources   map[string]struct{}
	sinkSucceeded int
	sinkSkipped   int
	sinkErrors    int
	sinkOutcomes  map[string]string

	sinkVtable      win32.IFileOperationProgressSinkVtbl
	sinkObj         [1]uintptr
	sinkInitialized bool
)

func sinkBegin(sources []string) {
	set := make(map[string]struct{}, len(sources))
	for _, p := range sources {
		set[strings.ToLower(normalizeForSink(p))] = struct{}{}
	}
	sinkSources = set
	sinkOutcomes = make(map[string]string, len(sources))
	sinkSucceeded, sinkSkipped, sinkErrors = 0, 0, 0
}

func sinkEnd() {
	sinkSources = nil
	sinkOutcomes = nil
}

// normalizeForSink はパスを比較用に正規化する。IShellItem::GetDisplayName は常に正規の長い形式の
// パスを返すため、渡した側（8.3 短縮名を含みうる %TEMP% など）も長い形式に揃えないと一致しない。
func normalizeForSink(path string) string {
	full, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if long, ok := longPathName(full); ok {
		return long
	}
	return full
}

func longPathName(path string) (string, bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", false
	}
	buf := make([]uint16, windows.MAX_PATH)
	n, err := windows.GetLongPathName(p, &buf[0], uint32(len(buf)))
	if err != nil {
		return "", false
	}
	if int(n) > len(buf) {
		buf = make([]uint16, n)
		if n, err = windows.GetLongPathName(p, &buf[0], uint32(len(buf))); err != nil {
			return "", false
		}
	}
	return windows.UTF16ToString(buf[:n]), true
}

// ensureSinkPointer は進み具合の通知を受け取る COM のオブジェクト（IFileOperation::Advise に渡す）。
func ensureSinkPointer() unsafe.Pointer {
	if !sinkInitialized {
		sinkVtable.QueryInterface = windows.NewCallback(sinkQueryInterface)
		sinkVtable.AddRef = windows.NewCallback(sinkAddRef)
		sinkVtable.Release = windows.NewCallback(sinkRelease)
		sinkVtable.StartOperations = windows.NewCallback(sinkOk)
		sinkVtable.FinishOperations = windows.NewCallback(sinkOkHr)
		sinkVtable.PreRenameItem = windows.NewCallback(sinkPreRename)
		sinkVtable.PostRenameItem = windows.NewCallback(sinkPostRename)
		sinkVtable.PreMoveItem = windows.NewCallback(sinkPreTransfer)
		sinkVtable.PostMoveItem = windows.NewCallback(sinkPostTransfer)
		sinkVtable.PreCopyItem = windows.NewCallback(sinkPreTransfer)
		sinkVtable.PostCopyItem = windows.NewCallback(sinkPostTransfer)
		sinkVtable.PreDeleteItem = windows.NewCallback(sinkPreDelete)
		sinkVtable.PostDeleteItem = windows.NewCallback(sinkPostDelete)
		sinkVtable.PreNewItem = windows.NewCallback(sinkPreRename)
		sinkVtable.PostNewItem = windows.NewCallback(sinkPostNew)
		sinkVtable.UpdateProgress = windows.NewCallback(sinkUpdateProgress)
		sinkVtable.ResetTimer = windows.NewCallback(sinkOk)
		sinkVtable.PauseTimer = windows.NewCallback(sinkOk)
		sinkVtable.ResumeTimer = windows.NewCallback(sinkOk)
		sinkObj[0] = uintptr(unsafe.Pointer(&sinkVtable))
		sinkInitialized = true
	}
	return unsafe.Pointer(&sinkObj[0])
}

// recordTransfer はコピー / 移動を終えた項目を数える。渡した項目だけを数える（フォルダの中身は対象外）。
func recordTransfer(item uintptr, hr int32, created uintptr) {
	path := itemPath(unsafe.Pointer(item))
	if path == "" {
		return
	}
	key := strings.ToLower(normalizeForSink(path))
	if _, ok := sinkSources[key]; !ok {
		return
	}
	switch {
	case hr == eUserCancelled || hr == hresultErrorCancelled:
		// 取り消されたものはどれにも数えない
	case hr < 0:
		sinkErrors++
		sinkOutcomes[key] = "error"
	case hr == noError || created != 0:
		sinkSucceeded++
		sinkOutcomes[key] = "done"
	default:
		// COPYENGINE_S_USER_IGNORED（同名ファイルのダイアログでスキップ）など、何もせずに成功扱いになったもの
		sinkSkipped++
		sinkOutcomes[key] = "skipped"
	}
}

// itemPath は IShellItem のファイルシステム上のパス。取れなければ空文字。
func itemPath(item unsafe.Pointer) string {
	if item == nil {
		return ""
	}
	var namePtr win32.PWSTR
	hr := (*win32.IShellItem)(item).GetDisplayName(win32.SIGDN_FILESYSPATH, &namePtr)
	if int32(hr) < 0 || namePtr == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(namePtr))
	return windows.UTF16PtrToString(namePtr)
}

func sinkQueryInterface(self, riid, ppv uintptr) uintptr {
	g := *(*windows.GUID)(unsafe.Pointer(riid))
	if g == iidIUnknown || g == iidIFileOperationProgressSink {
		*(*uintptr)(unsafe.Pointer(ppv)) = self
		return 0
	}
	*(*uintptr)(unsafe.Pointer(ppv)) = 0
	return uintptr(uint32(eNoInterface))
}

// プロセスの終了まで残すので、参照の数は数えない
func sinkAddRef(self uintptr) uintptr  { return 1 }
func sinkRelease(self uintptr) uintptr { return 1 }

func sinkOk(self uintptr) uintptr                                         { return 0 }
func sinkOkHr(self, hr uintptr) uintptr                                   { return 0 }
func sinkPreRename(self, flags, item, name uintptr) uintptr               { return 0 }
func sinkPostRename(self, flags, item, name, hr, created uintptr) uintptr { return 0 }
func sinkPreTransfer(self, flags, item, destFolder, name uintptr) uintptr { return 0 }

func sinkPostTransfer(self, flags, item, destFolder, name, hr, created uintptr) (result uintptr) {
	defer func() {
		// panic がネイティブ側へ抜けるとプロセスごと落ちるので、記録だけして続ける
		if r := recover(); r != nil {
			common.Write(fmt.Sprintf("fileop sink: %v", r))
		}
	}()
	recordTransfer(item, int32(hr), created)
	return 0
}

func sinkPreDelete(self, flags, item uintptr) uintptr                                     { return 0 }
func sinkPostDelete(self, flags, item, hr, created uintptr) uintptr                       { return 0 }
func sinkPostNew(self, flags, folder, name, template, attrs, hr, created uintptr) uintptr { return 0 }
func sinkUpdateProgress(self, total, done uintptr) uintptr                                { return 0 }
