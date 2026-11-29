package commands

import (
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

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

	sinkVtable      [19]uintptr
	sinkObj         [1]uintptr
	sinkInitialized bool
)

func sinkBegin(sources []string) {
	set := make(map[string]struct{}, len(sources))
	for _, p := range sources {
		set[strings.ToLower(normalizeForSink(p))] = struct{}{}
	}
	sinkSources = set
	sinkSucceeded, sinkSkipped, sinkErrors = 0, 0, 0
}

func sinkEnd() {
	sinkSources = nil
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
		sinkVtable[0] = windows.NewCallback(sinkQueryInterface)
		sinkVtable[1] = windows.NewCallback(sinkAddRef)
		sinkVtable[2] = windows.NewCallback(sinkRelease)
		sinkVtable[3] = windows.NewCallback(sinkOk)            // StartOperations
		sinkVtable[4] = windows.NewCallback(sinkOkHr)          // FinishOperations
		sinkVtable[5] = windows.NewCallback(sinkPreRename)     // PreRenameItem
		sinkVtable[6] = windows.NewCallback(sinkPostRename)    // PostRenameItem
		sinkVtable[7] = windows.NewCallback(sinkPreTransfer)   // PreMoveItem
		sinkVtable[8] = windows.NewCallback(sinkPostTransfer)  // PostMoveItem
		sinkVtable[9] = windows.NewCallback(sinkPreTransfer)   // PreCopyItem
		sinkVtable[10] = windows.NewCallback(sinkPostTransfer) // PostCopyItem
		sinkVtable[11] = windows.NewCallback(sinkPreDelete)    // PreDeleteItem
		sinkVtable[12] = windows.NewCallback(sinkPostDelete)   // PostDeleteItem
		sinkVtable[13] = windows.NewCallback(sinkPreRename)    // PreNewItem
		sinkVtable[14] = windows.NewCallback(sinkPostNew)      // PostNewItem
		sinkVtable[15] = windows.NewCallback(sinkUpdateProgress)
		sinkVtable[16] = windows.NewCallback(sinkOk) // ResetTimer
		sinkVtable[17] = windows.NewCallback(sinkOk) // PauseTimer
		sinkVtable[18] = windows.NewCallback(sinkOk) // ResumeTimer
		sinkObj[0] = uintptr(unsafe.Pointer(&sinkVtable[0]))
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
	if _, ok := sinkSources[strings.ToLower(normalizeForSink(path))]; !ok {
		return
	}
	switch {
	case hr == eUserCancelled || hr == hresultErrorCancelled:
		// 取り消されたものはどれにも数えない
	case hr < 0:
		sinkErrors++
	case hr == noError || created != 0:
		sinkSucceeded++
	default:
		// COPYENGINE_S_USER_IGNORED（同名ファイルのダイアログでスキップ）など、何もせずに成功扱いになったもの
		sinkSkipped++
	}
}

// itemPath は IShellItem のファイルシステム上のパス。取れなければ空文字。
func itemPath(item unsafe.Pointer) string {
	if item == nil {
		return ""
	}
	var namePtr uintptr
	// IShellItem::GetDisplayName (vtable 5)
	hr := interop.HRESULT(item, 5, sigdnFilesysPath, uintptr(unsafe.Pointer(&namePtr)))
	if hr < 0 || namePtr == 0 {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(namePtr))
	return windows.UTF16PtrToString((*uint16)(unsafe.Pointer(namePtr)))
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
		// 例外（panic）をネイティブ側へ投げると落ちるので、記録だけして続ける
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
