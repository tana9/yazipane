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
	var done []string
	for _, parent := range menuParents {
		if err := registerMenuAt(parent, exe); err != nil {
			// 途中までの登録を戻し、一部の場所だけ登録された半端な状態を残さない
			for _, p := range done {
				_ = deleteKeyTree(registry.CURRENT_USER, p+`\`+menuKey)
			}
			return err
		}
		done = append(done, parent)
	}
	interop.ShowInfo(fmt.Sprintf(
		"エクスプローラーの右クリックメニューに「%s」を追加しました。\n\n"+
			"Windows 11 では「その他のオプションを確認」の中に表示されます。\n"+
			"登録した exe: %s\n（exe を移動したら、もう一度 --register を実行してください）",
		menuLabel, exe))
	return nil
}

// registerMenuAt は 1 つの登録先（parent）に yazipane のメニューを登録する。
func registerMenuAt(parent, exe string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, parent+`\`+menuKey, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	err = key.SetStringValue("", menuLabel)
	if err == nil {
		err = key.SetStringValue("Icon", fmt.Sprintf("\"%s\",0", exe))
	}
	key.Close()
	if err != nil {
		return err
	}

	cmdKey, _, err := registry.CreateKey(registry.CURRENT_USER, parent+`\`+menuKey+`\command`, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	err = cmdKey.SetStringValue("", fmt.Sprintf("\"%s\" \"%%V\"", exe))
	cmdKey.Close()
	return err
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
