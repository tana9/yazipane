package commands

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"

	"github.com/tana9/yazipane/internal/common"
	"github.com/tana9/yazipane/internal/interop"
)

const (
	menuKey   = "yazipane"
	menuLabel = "yazipane で開く"
)

// フォルダ / フォルダの背景（中を開いた状態で何もないところ）/ ドライブ の右クリックメニュー
var menuParents = []string{
	`Software\Classes\Directory\shell`,
	`Software\Classes\Directory\Background\shell`,
	`Software\Classes\Drive\shell`,
}

// Register は --register: エクスプローラーの右クリックメニューに「yazipane で開く」を追加する
// （現在のユーザーのみ。管理者権限は不要）。登録するのはこの exe の場所なので、exe を移動したら登録し直す。
func Register() error {
	exe, err := os.Executable()
	if err != nil {
		return common.Errorf("exe の場所が分かりません。")
	}
	entry := menuEntry{
		label:   menuLabel,
		icon:    fmt.Sprintf("\"%s\",0", exe),
		command: fmt.Sprintf("\"%s\" \"%%V\"", exe),
	}
	if err := registerMenus(menuParents, entry); err != nil {
		return err
	}
	interop.ShowInfo(fmt.Sprintf(
		"エクスプローラーの右クリックメニューに「%s」を追加しました。\n\n"+
			"Windows 11 では「その他のオプションを確認」の中に表示されます。\n"+
			"登録した exe: %s\n（exe を移動したら、もう一度 --register を実行してください）",
		menuLabel, exe))
	return nil
}

// menuEntry は 1 つの登録先に書くメニューの内容。
type menuEntry struct {
	label, icon, command string
}

// registerMenus は parents のすべてに entry を登録する。途中で失敗したら、書きかけの場所も含めて登録前の状態に戻す
// （一部の場所だけ登録された状態を残さず、以前の登録も消さない）。
func registerMenus(parents []string, entry menuEntry) error {
	previous := make([]*menuEntry, len(parents))
	for i, parent := range parents {
		var err error
		if previous[i], err = readMenu(parent); err != nil {
			return err
		}
	}
	for i, parent := range parents {
		if err := writeMenu(parent, entry); err != nil {
			for j := range i + 1 {
				if previous[j] == nil {
					_ = deleteKeyTree(registry.CURRENT_USER, parents[j]+`\`+menuKey)
				} else {
					_ = writeMenu(parents[j], *previous[j])
				}
			}
			return err
		}
	}
	return nil
}

// readMenu は登録済みのメニューの内容を返す。登録が無ければ nil。
func readMenu(parent string) (*menuEntry, error) {
	var entry menuEntry
	for _, v := range []struct {
		path, name string
		out        *string
	}{
		{parent + `\` + menuKey, "", &entry.label},
		{parent + `\` + menuKey, "Icon", &entry.icon},
		{parent + `\` + menuKey + `\command`, "", &entry.command},
	} {
		key, err := registry.OpenKey(registry.CURRENT_USER, v.path, registry.QUERY_VALUE)
		if err == registry.ErrNotExist {
			return nil, nil // 一部だけのものは、登録として動かないので戻す対象にしない
		}
		if err != nil {
			return nil, err
		}
		*v.out, _, err = key.GetStringValue(v.name)
		key.Close()
		if err != nil && err != registry.ErrNotExist {
			return nil, err
		}
	}
	return &entry, nil
}

// writeMenu は 1 つの登録先（parent）に yazipane のメニューを書く。
func writeMenu(parent string, entry menuEntry) error {
	for _, v := range []struct{ path, name, value string }{
		{parent + `\` + menuKey, "", entry.label},
		{parent + `\` + menuKey, "Icon", entry.icon},
		{parent + `\` + menuKey + `\command`, "", entry.command},
	} {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, v.path, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = key.SetStringValue(v.name, v.value)
		key.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// Unregister は --unregister: Register で追加したメニューを消す。
func Unregister() error {
	for _, parent := range menuParents {
		if err := deleteKeyTree(registry.CURRENT_USER, parent+`\`+menuKey); err != nil {
			return err
		}
	}
	interop.ShowInfo(fmt.Sprintf("エクスプローラーの右クリックメニューから「%s」を削除しました。", menuLabel))
	return nil
}

func deleteKeyTree(root registry.Key, path string) error {
	k, err := registry.OpenKey(root, path, registry.ALL_ACCESS)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	subkeys, err := k.ReadSubKeyNames(-1)
	k.Close()
	if err != nil {
		return err
	}
	for _, sub := range subkeys {
		if err := deleteKeyTree(root, path+`\`+sub); err != nil {
			return err
		}
	}
	if err := registry.DeleteKey(root, path); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}
