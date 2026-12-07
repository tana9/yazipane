package commands

// --network: エクスプローラーの「ネットワーク」に出るコンピューターの一覧（Alt+D →「サーバーを指定…」→「探す…」）。
// ネットワーク探索（fdPHost / FDResPub など）が無効の環境では何も返らない。探すのに時間がかかることがあるので、
// 選ばれたときだけ呼ばれ、networkTimeout で諦める。

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

const networkTimeout = 10 * time.Second

var (
	folderIDNetwork = interop.GUID("{D20BEEC4-5CA8-4905-AE3B-BF251EA09B53}")
	bhidEnumItems   = interop.GUID("{94F60519-2850-4924-AA5A-D15E84868039}")
)

// networkComputer は「ネットワーク」の項目のうち、\\名前 で開けるもの。
type networkComputer struct {
	Path string // \\NAS
	Name string // エクスプローラーでの表示名
}

// Network は --network: ネットワーク上のコンピューターを「\\名前\t表示名」の行で書く。
// networkTimeout までに探し終わらなければ、それまでに見つかったものを書く（1 台も無ければエラー）。
func Network(_ []string) int {
	found := &computerList{}
	_, timedOut, err := runWithTimeout(networkTimeout, func() (struct{}, error) {
		return struct{}{}, enumNetwork(found)
	})
	list := found.sorted()
	if err != nil {
		return writeCommandErr(err)
	}
	if timedOut {
		common.Write(fmt.Sprintf("network: 時間切れ（%d 台）", len(list)))
		if len(list) == 0 {
			return writeCommandErr(common.Errorf("ネットワーク上のコンピューターを探しきれませんでした"))
		}
	}
	for _, c := range list {
		fmt.Fprintf(os.Stdout, "%s\t%s\n", oneLine(c.Path), oneLine(c.Name))
	}
	return 0
}

// computerList は見つかったコンピューター。探している途中でも読めるよう、排他して足す。
type computerList struct {
	mu   sync.Mutex
	list []networkComputer
}

func (l *computerList) add(c networkComputer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, c)
}

func (l *computerList) sorted() []networkComputer {
	l.mu.Lock()
	defer l.mu.Unlock()
	return sortComputers(slices.Clone(l.list))
}

// enumNetwork は「ネットワーク」フォルダの項目を列挙して found に足す（シェルの COM なので専用の OS スレッドで STA にする）。
func enumNetwork(found *computerList) error {
	failed := func(error) error {
		return common.Errorf("ネットワークの一覧を取得できません")
	}
	end, err := interop.ComSession()
	if err != nil {
		return failed(err)
	}
	defer end()

	var folder *win32.IShellItem
	fid := syscall.GUID(folderIDNetwork)
	if err := interop.Check(int32(win32.SHGetKnownFolderItem(&fid, 0, 0, &win32.IID_IShellItem, unsafe.Pointer(&folder)))); err != nil {
		return failed(err)
	}
	defer folder.Release()

	var items *win32.IEnumShellItems
	bhid := syscall.GUID(bhidEnumItems)
	if err := interop.Check(int32(folder.BindToHandler(nil, &bhid, &win32.IID_IEnumShellItems, unsafe.Pointer(&items)))); err != nil {
		return failed(err)
	}
	defer items.Release()

	for {
		var item *win32.IShellItem
		var fetched uint32
		if hr := items.Next(1, &item, &fetched); hr != 0 || fetched == 0 || item == nil {
			break
		}
		path := displayName(item, win32.SIGDN_DESKTOPABSOLUTEPARSING)
		name := displayName(item, win32.SIGDN_NORMALDISPLAY)
		item.Release()
		if c, ok := computerOf(path, name); ok {
			found.add(c)
		}
	}
	return nil
}

// displayName は IShellItem の名前を読む（読めなければ空文字列）。
func displayName(item *win32.IShellItem, kind win32.SIGDN) string {
	var p *uint16
	if interop.Check(int32(item.GetDisplayName(kind, &p))) != nil || p == nil {
		return ""
	}
	defer win32.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p)
}

// computerOf は「ネットワーク」の項目のうち、\\名前 の形のもの（SMB で開けるコンピューター）だけを返す。
// メディアサーバーやプリンターなど、ほかの形の項目は除く。
func computerOf(path, name string) (networkComputer, bool) {
	server, ok := serverName(path)
	if !ok || !strings.HasPrefix(path, `\\`) {
		return networkComputer{}, false
	}
	if strings.EqualFold(name, server) {
		name = ""
	}
	return networkComputer{Path: `\\` + server, Name: name}, true
}

// sortComputers は名前順にし、同じコンピューター（大文字小文字を区別しない）を 1 つにする。
// 同じコンピューターが表示名の有る・無いで重なったら、表示名の有るほうを残す。
func sortComputers(list []networkComputer) []networkComputer {
	slices.SortFunc(list, func(a, b networkComputer) int {
		if c := strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path)); c != 0 {
			return c
		}
		if (a.Name == "") != (b.Name == "") {
			if a.Name != "" {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path+"\t"+a.Name, b.Path+"\t"+b.Name)
	})
	return slices.CompactFunc(list, func(a, b networkComputer) bool {
		return strings.EqualFold(a.Path, b.Path)
	})
}
