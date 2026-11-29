package launch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

// 前回のウィンドウの位置・大きさ・最大化の状態（%LOCALAPPDATA%\yazipane\window.txt）。
// 中身は 1 行: 「最大化なら 1」 通常時の左 上 右 下（スクリーン座標）。

// SavedPlacement は保存されたウィンドウの状態。
type SavedPlacement struct {
	Maximized bool
	Left      int32
	Top       int32
	Right     int32
	Bottom    int32
}

func (s SavedPlacement) String() string {
	m := 0
	if s.Maximized {
		m = 1
	}
	return fmt.Sprintf("%d %d %d %d %d", m, s.Left, s.Top, s.Right, s.Bottom)
}

// ParseSavedPlacement は記録した形式の文字列を読む。壊れていれば ok=false。
func ParseSavedPlacement(text string) (SavedPlacement, bool) {
	nums, ok := common.ParseInt32Fields(text, 5)
	if !ok {
		return SavedPlacement{}, false
	}
	if nums[3]-nums[1] < 100 || nums[4]-nums[2] < 100 {
		return SavedPlacement{}, false
	}
	return SavedPlacement{nums[0] == 1, nums[1], nums[2], nums[3], nums[4]}, true
}

func placementFilePath(stateDir string) string {
	return filepath.Join(stateDir, "window.txt")
}

// LoadPlacement は前回の状態。記録が無い・壊れている・今はどのモニターにも映らない位置なら ok=false。
func LoadPlacement(stateDir string) (SavedPlacement, bool) {
	data, err := os.ReadFile(placementFilePath(stateDir))
	if err != nil {
		return SavedPlacement{}, false
	}
	s, ok := ParseSavedPlacement(strings.TrimSpace(string(data)))
	if !ok {
		return SavedPlacement{}, false
	}
	rect := interop.RECT{Left: s.Left, Top: s.Top, Right: s.Right, Bottom: s.Bottom}
	if monitorFromRect(rect) == 0 {
		return SavedPlacement{}, false
	}
	return s, true
}

// SavePlacement はウィンドウの状態を保存する。失敗は無視する。
func SavePlacement(stateDir string, s SavedPlacement) {
	_ = os.WriteFile(placementFilePath(stateDir), []byte(s.String()+"\n"), 0o666)
}

const (
	swShowNormal    = 1
	swShowMinimized = 2
	swShowMaximized = 3

	monitorDefaultToNull = 0
)

type windowPlacementStruct struct {
	length           uint32
	flags            uint32
	showCmd          uint32
	ptMinPosition    interop.POINT
	ptMaxPosition    interop.POINT
	rcNormalPosition interop.RECT
}

var (
	procGetWindowPlacement = user32.NewProc("GetWindowPlacement")
	procSetWindowPlacement = user32.NewProc("SetWindowPlacement")
	procMonitorFromRect    = user32.NewProc("MonitorFromRect")
)

func monitorFromRect(r interop.RECT) uintptr {
	ret, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), monitorDefaultToNull)
	return ret
}

// ApplyPlacement は保存済みの状態をウィンドウへ適用する。
func ApplyPlacement(hwnd uintptr, s SavedPlacement) {
	wp := windowPlacementStruct{
		showCmd:          swShowNormal,
		rcNormalPosition: interop.RECT{Left: s.Left, Top: s.Top, Right: s.Right, Bottom: s.Bottom},
	}
	if s.Maximized {
		wp.showCmd = swShowMaximized
	}
	wp.length = uint32(unsafe.Sizeof(wp))
	procSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp)))
}

// CurrentPlacement は今の状態。最小化中は記録しない（次回に最小化で開かないよう）ので ok=false。
func CurrentPlacement(hwnd uintptr) (SavedPlacement, bool) {
	wp := windowPlacementStruct{}
	wp.length = uint32(unsafe.Sizeof(wp))
	r, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp)))
	if r == 0 || wp.showCmd == swShowMinimized {
		return SavedPlacement{}, false
	}
	rect := wp.rcNormalPosition
	return SavedPlacement{wp.showCmd == swShowMaximized, rect.Left, rect.Top, rect.Right, rect.Bottom}, true
}
