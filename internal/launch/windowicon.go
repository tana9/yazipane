package launch

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

// WezTerm のウィンドウに yazipane のアイコンと AppUserModelID を設定する。
// - WM_SETICON: タイトルバー / Alt+Tab のアイコン
// - AppUserModelID: タスクバーで普段の WezTerm と別のグループにし、yazipane のアイコンで表示する
// アイコンは読み込んだプロセスが持ち主なので、WezTerm が終了するまでこのプロセスを残しておく。

const appID = "tana9.yazipane"

const (
	wmSetIcon = 0x80
	wmGetIcon = 0x7F
	iconSmall = 0
	iconBig   = 1

	imageIcon = 1

	smCxIcon   = 11
	smCxSmIcon = 49

	vtLPWSTR = 31

	appIconResourceID = 32512
)

var (
	iidIPropertyStore = interop.GUID("{886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99}")
	fmtidAppUserModel = interop.GUID("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}")

	pkeyAppUserModelRelaunchCommand             = propertyKey{fmtidAppUserModel, 2}
	pkeyAppUserModelRelaunchIconResource        = propertyKey{fmtidAppUserModel, 3}
	pkeyAppUserModelRelaunchDisplayNameResource = propertyKey{fmtidAppUserModel, 4}
	pkeyAppUserModelID                          = propertyKey{fmtidAppUserModel, 5}

	procSendMessageW                = user32.NewProc("SendMessageW")
	procGetDpiForWindow             = user32.NewProc("GetDpiForWindow")
	procDestroyIcon                 = user32.NewProc("DestroyIcon")
	procGetSystemMetricsForDpi      = user32.NewProc("GetSystemMetricsForDpi")
	procLoadImageW                  = user32.NewProc("LoadImageW")
	procExtractIconExW              = shell32.NewProc("ExtractIconExW")
	procSHGetPropertyStoreForWindow = shell32.NewProc("SHGetPropertyStoreForWindow")
)

type propertyKey struct {
	fmtid windows.GUID
	pid   uint32
}

// PROPVARIANT（x64 では 24 バイト）。文字列（VT_LPWSTR）だけを使う。
type propVariant struct {
	vt uint16
	_  [6]byte
	p  *uint16
	_  [16 - unsafe.Sizeof(uintptr(0))]byte
}

// ApplyIconAndWait は wezterm のウィンドウを待ってアイコンと AppUserModelID を設定し、
// WezTerm が終了するまで待つ。stateDir はウィンドウの位置を記録する場所。restore は前回のウィンドウの
// 位置（hasRestore が false なら WezTerm 側で最大化している）。
func ApplyIconAndWait(wezterm *exec.Cmd, stateDir string, restore SavedPlacement, hasRestore bool) {
	hwnd := waitForMainWindow(wezterm.Process.Pid, 30*time.Second)

	done := make(chan error, 1)
	go func() { done <- wezterm.Wait() }()

	if hwnd == 0 {
		common.Write("window icon: WezTerm のウィンドウが見つからない")
		<-done
		return
	}
	common.Write(fmt.Sprintf("window icon: hwnd=0x%X restore=%+v", hwnd, restore))

	if hasRestore {
		ApplyPlacement(hwnd, restore)
	}
	setAppUserModelID(hwnd)

	// 終了まで時々確認し、WezTerm 側でアイコンが設定し直された場合は付け直す。
	// 拡大率の違うモニターへ移った（DPI が変わった）場合は、その大きさで読み直す。
	// ウィンドウの位置・大きさが変わったら、次回の起動のために記録する。
	state := newIconPollState(hwnd)
	for {
		select {
		case <-done:
			return
		case <-time.After(time.Second):
		}
		state.pollOnce(hwnd, stateDir)
	}
}

// iconPollState は ApplyIconAndWait が 1 秒ごとに確認する間、前回の値を覚えておくためのもの。
type iconPollState struct {
	dpi        uint32
	big, small uintptr
	placement  SavedPlacement
}

func newIconPollState(hwnd uintptr) iconPollState {
	dpi := windowDpi(hwnd)
	big, small := loadIcons(hwnd, dpi)
	placement, _ := CurrentPlacement(hwnd)
	return iconPollState{dpi: dpi, big: big, small: small, placement: placement}
}

// pollOnce は 1 秒ごとの確認の 1 回分: ウィンドウの位置の記録、DPI が変わっていればアイコンの読み直し、
// 変わっていなければ WezTerm 側でアイコンが付け直されていないかの確認、を行う。
func (s *iconPollState) pollOnce(hwnd uintptr, stateDir string) {
	if current, ok := CurrentPlacement(hwnd); ok && current != s.placement {
		s.placement = current
		SavePlacement(stateDir, current)
	}

	now := windowDpi(hwnd)
	if now != s.dpi {
		oldBig, oldSmall := s.big, s.small
		s.dpi = now
		s.big, s.small = loadIcons(hwnd, s.dpi)
		destroyIconIfAny(oldBig)
		destroyIconIfAny(oldSmall)
	} else if s.big != 0 {
		cur, _, _ := procSendMessageW.Call(hwnd, wmGetIcon, iconBig, 0)
		if cur != s.big {
			procSendMessageW.Call(hwnd, wmSetIcon, iconBig, s.big)
			procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, s.small)
		}
	}
}

func windowDpi(hwnd uintptr) uint32 {
	r, _, _ := procGetDpiForWindow.Call(hwnd)
	if r == 0 {
		return 96
	}
	return uint32(r)
}

func destroyIconIfAny(icon uintptr) {
	if icon != 0 {
		procDestroyIcon.Call(icon)
	}
}

func waitForMainWindow(pid int, timeout time.Duration) uintptr {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processRunning(pid) {
			return 0
		}
		if hwnd := mainWindowHandle(pid); hwnd != 0 {
			return hwnd
		}
		time.Sleep(200 * time.Millisecond)
	}
	return 0
}

func processRunning(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	const stillActive = 259
	var exitCode uint32
	if err := windows.GetExitCodeProcess(h, &exitCode); err != nil {
		return false
	}
	return exitCode == stillActive
}

func loadIcons(hwnd uintptr, dpi uint32) (big, small uintptr) {
	bigSize, _, _ := procGetSystemMetricsForDpi.Call(smCxIcon, uintptr(dpi))
	smallSize, _, _ := procGetSystemMetricsForDpi.Call(smCxSmIcon, uintptr(dpi))

	// ApplicationIcon で埋め込んだアイコン（リソース ID 32512）を、ウィンドウの DPI に合った大きさで読む
	hInst, _ := interop.GetModuleHandle("")
	big, _, _ = procLoadImageW.Call(hInst, appIconResourceID, imageIcon, bigSize, bigSize, 0)
	small, _, _ = procLoadImageW.Call(hInst, appIconResourceID, imageIcon, smallSize, smallSize, 0)
	if big == 0 || small == 0 {
		// リソース ID が違う場合の予備: exe の最初のアイコン
		if exe, err := os.Executable(); err == nil {
			if exePtr, err := windows.UTF16PtrFromString(exe); err == nil {
				var l, s uintptr
				procExtractIconExW.Call(uintptr(unsafe.Pointer(exePtr)), 0, uintptr(unsafe.Pointer(&l)), uintptr(unsafe.Pointer(&s)), 1)
				runtime.KeepAlive(exePtr)
				// ExtractIconExW は常に両方のサイズを読み込むので、使わない方は自分で破棄する
				if big == 0 {
					big = l
				} else {
					destroyIconIfAny(l)
				}
				if small == 0 {
					small = s
				} else {
					destroyIconIfAny(s)
				}
			}
		}
	}
	common.Write(fmt.Sprintf("window icon: dpi=%d big=%dpx(0x%X) small=%dpx(0x%X)", dpi, bigSize, big, smallSize, small))

	if big != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconBig, big)
	}
	if small != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, small)
	}
	return big, small
}

// setAppUserModelID はウィンドウ単位の AppUserModelID を設定する。タスクバーで普段の WezTerm と
// 別グループになり、ピン留めしたときは yazipane.exe が起動されるようにする。
func setAppUserModelID(hwnd uintptr) {
	iid := iidIPropertyStore
	var store unsafe.Pointer
	hr, _, _ := procSHGetPropertyStoreForWindow.Call(hwnd, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&store)))
	if int32(hr) < 0 {
		common.Write(fmt.Sprintf("window icon: SHGetPropertyStoreForWindow failed 0x%08X", uint32(int32(hr))))
		return
	}
	defer interop.Release(store)

	exe, _ := os.Executable()
	setPropString(store, pkeyAppUserModelID, appID)
	setPropString(store, pkeyAppUserModelRelaunchCommand, fmt.Sprintf("\"%s\"", exe))
	setPropString(store, pkeyAppUserModelRelaunchIconResource, fmt.Sprintf("%s,0", exe))
	setPropString(store, pkeyAppUserModelRelaunchDisplayNameResource, "yazipane")
	(*win32.IPropertyStore)(store).Commit()
}

func setPropString(store unsafe.Pointer, key propertyKey, value string) {
	p, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return
	}
	pv := propVariant{vt: vtLPWSTR, p: p}
	// IPropertyStore::SetValue (vtable 6)。値はコピーされるので、呼び出し後に解放してよい
	hr := (*win32.IPropertyStore)(store).SetValue((*win32.PROPERTYKEY)(unsafe.Pointer(&key)), (*win32.PROPVARIANT)(unsafe.Pointer(&pv)))
	if int32(hr) < 0 {
		common.Write(fmt.Sprintf("window icon: SetValue failed 0x%08X", uint32(hr)))
	}
}
