package commands

import (
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

const (
	driveRemovable = 2
	driveFixed     = 3
	driveRemote    = 4
	driveCDROM     = 5
	driveRAMDisk   = 6

	semFailCriticalErrors = 0x1

	errorConnectionUnavail = 1201
)

var procWNetGetConnectionW = interop.Mpr.NewProc("WNetGetConnectionW")

// List は --drives: ドライブの一覧を「ドライブ\t説明」の行で標準出力に書き、続けて共有フォルダの候補を
// 「\\server\share\t説明」の行で書く（yazi のプラグインがドライブの切り替えに使う）。
func List(_ []string) int {
	// メディアの無いドライブで「ディスクを挿入してください」のダイアログを出さない
	windows.SetErrorMode(semFailCriticalErrors)
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return writeCommandErr(common.Errorf("ドライブの一覧を取得できません"))
	}
	var mapped []string
	for i := range 26 {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		desc, unc := describe(root)
		fmt.Fprintf(os.Stdout, "%s\t%s\n", root, desc)
		if unc != "" {
			mapped = append(mapped, unc)
		}
	}
	for _, s := range listShareCandidates(mapped) {
		fmt.Fprintf(os.Stdout, "%s\t%s\n", s.Root, oneLine(s.Desc))
	}
	return 0
}

// oneLine は改行やタブを空白にする（1 行 1 項目の出力を崩さないため）。
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7F {
			return ' '
		}
		return r
	}, s)
}

// Free は --free <パス>: そのパスのドライブの空き容量を「空き 120 GB / 500 GB」の形で書く（ステータスバー用）。
func Free(args []string) int {
	if len(args) != 1 {
		return writeCommandErr(common.Errorf("使い方: --free <パス>"))
	}
	windows.SetErrorMode(semFailCriticalErrors)
	free, total, err := diskFreeSpace(args[0])
	if err != nil || total == 0 {
		return writeCommandErr(common.Errorf("空き容量を取得できません: %s", args[0]))
	}
	fmt.Fprintf(os.Stdout, "空き %s / %s", formatSize(free), formatSize(total))
	return 0
}

func diskFreeSpace(dir string) (free, total uint64, err error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, err
	}
	err = windows.GetDiskFreeSpaceEx(p, &free, &total, nil)
	return free, total, err
}

// describe はドライブの説明と、ネットワーク ドライブなら割り当て先（\\server\share。それ以外は空）を返す。
func describe(root string) (desc, unc string) {
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return "ドライブ", ""
	}
	driveType := windows.GetDriveType(p)
	var kind string
	switch driveType {
	case driveRemovable:
		kind = "リムーバブル"
	case driveFixed:
		kind = "ローカル ディスク"
	case driveRemote:
		kind = "ネットワーク"
	case driveCDROM:
		kind = "CD / DVD"
	case driveRAMDisk:
		kind = "RAM ディスク"
	default:
		kind = "ドライブ"
	}
	if driveType == driveRemote {
		// 割り当てを問い合わせるのはネットワーク ドライブだけ（WNetGetConnection はプロバイダーを順に問い合わせる）
		if unc, ok := remoteName(root); ok {
			return kind + "  " + unc, unc
		}
		return kind, ""
	}

	label, ok := volumeLabel(root)
	if !ok {
		return kind + "（メディアなし）", ""
	}
	name := kind
	if label != "" {
		name = label
	}
	if free, total, err := diskFreeSpace(root); err == nil && total > 0 {
		name = fmt.Sprintf("空き %s / %s  %s", formatSize(free), formatSize(total), name)
	}
	return name, ""
}

func volumeLabel(root string) (string, bool) {
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return "", false
	}
	buf := make([]uint16, 261)
	if err := windows.GetVolumeInformation(p, &buf[0], uint32(len(buf)), nil, nil, nil, nil, 0); err != nil {
		return "", false
	}
	return windows.UTF16ToString(buf), true
}

// remoteName はドライブに割り当てた共有を返す。保存された割り当てで今は未接続のもの
// （ERROR_CONNECTION_UNAVAIL。エクスプローラーで赤い × が付くもの）も、割り当て先は返る。
func remoteName(root string) (string, bool) {
	local := strings.TrimRight(root, `\`)
	p, err := windows.UTF16PtrFromString(local)
	if err != nil {
		return "", false
	}
	buf := make([]uint16, 1024)
	length := uint32(len(buf))
	ret, _, _ := procWNetGetConnectionW.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&length)),
	)
	if ret != 0 && ret != errorConnectionUnavail {
		return "", false
	}
	name := windows.UTF16ToString(buf)
	return name, name != ""
}

// formatSize はバイト数を単位つきの文字列にする（例: "1.5 KB"）。
func formatSize(bytes uint64) string {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	v := float64(bytes)
	u := 0
	for v >= 1024 && u < len(units)-1 {
		v /= 1024
		u++
	}
	if u == 0 {
		return fmt.Sprintf("%d B", bytes)
	}
	s := fmt.Sprintf("%.1f", v)
	s = strings.TrimSuffix(s, ".0")
	return s + " " + units[u]
}
