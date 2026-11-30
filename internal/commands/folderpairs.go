package commands

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/sys/windows"

	"github.com/tana9/yazipane/internal/common"
)

// MaxPairs は保存できるフォルダの組の上限。
const MaxPairs = 360

// Pair は名前付きの左右フォルダ。
type Pair struct {
	Name  string
	Left  string
	Right string
}

// FolderPairs は名前付きの左右フォルダと復元履歴を扱う。
func FolderPairs(args []string) int {
	root := os.Getenv("YAZIPANE_STATE_DIR")
	if root == "" {
		return writeCommandErr(common.Errorf("保存先が指定されていません"))
	}
	dir := filepath.Join(root, "pairs")

	switch {
	case len(args) == 1 && (args[0] == "list" || args[0] == "list-recent"):
		pairs, err := ListPairs(dir)
		if err != nil {
			return writeCommandErr(err)
		}
		if args[0] == "list-recent" {
			sortRecentPairs(dir, pairs)
		}
		for _, p := range pairs {
			fmt.Fprintf(os.Stdout, "%s\t%s\t%s\n", p.Name, p.Left, p.Right)
		}
		return 0
	case len(args) == 4 && args[0] == "save":
		if err := SavePair(dir, args[1], args[2], args[3]); err != nil {
			return writeCommandErr(err)
		}
		return 0
	case len(args) == 2 && args[0] == "delete":
		if err := DeletePair(dir, args[1]); err != nil {
			return writeCommandErr(err)
		}
		return 0
	case len(args) == 2 && args[0] == "used":
		if err := MarkPairUsed(dir, args[1]); err != nil {
			return writeCommandErr(err)
		}
		return 0
	default:
		return writeCommandErr(common.Errorf("使い方: --pairs list | list-recent | save <名前> <左> <右> | delete <名前> | used <名前>"))
	}
}

// sortRecentPairs は使った時刻が新しい順にする。同時刻・未使用は名前順のまま。
func sortRecentPairs(dir string, pairs []Pair) {
	times := make(map[string]time.Time, len(pairs))
	for _, pair := range pairs {
		key, err := pairKey(pair.Name)
		if err != nil {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, "recent", key)); err == nil {
			times[pair.Name] = info.ModTime()
		}
	}
	slices.SortStableFunc(pairs, func(a, b Pair) int {
		return times[b.Name].Compare(times[a.Name])
	})
}

// MarkPairUsed は組の内容を変えずに、復元を指示した時刻を記録する。
func MarkPairUsed(dir, name string) error {
	key, err := pairKey(name)
	if err != nil {
		return err
	}
	if !fileExists(filepath.Join(dir, key)) {
		return common.Errorf("保存された組が見つかりません")
	}
	recent := filepath.Join(dir, "recent")
	if err := os.MkdirAll(recent, 0o777); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(recent, key), nil, 0o666)
}

// writeErr はエラーを標準エラー出力に書く（改行なし。yazi 側が stderr をそのまま通知に使う）。
func writeErr(err error) {
	fmt.Fprint(os.Stderr, err.Error())
}

// writeCommandErr はエラーを書いて 1 を返す（サブコマンドの一般的な異常終了コード）。
// 1 以外の終了コードを返したい場合は writeErr を直接使う。
func writeCommandErr(err error) int {
	writeErr(err)
	return 1
}

func pairKey(name string) (string, error) {
	if strings.TrimSpace(name) == "" || len([]rune(name)) > 80 || containsControl(name) {
		return "", common.Errorf("名前は 1〜80 文字で入力してください")
	}
	sum := sha256.Sum256([]byte(name))
	return strings.ToUpper(hex.EncodeToString(sum[:])) + ".txt", nil
}

func containsControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// ListPairs は dir に保存されたフォルダの組を名前の昇順で返す。
func ListPairs(dir string) ([]Pair, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			// 保存先のフォルダがまだ無い（一度も保存していない）のは正常
			return nil, nil
		}
		return nil, err
	}
	var result []Pair
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
		for i := range lines {
			lines[i] = strings.TrimSuffix(lines[i], "\r")
		}
		if len(lines) != 3 || lines[0] == "" || lines[1] == "" || lines[2] == "" {
			return nil, common.Errorf("フォルダの組を読み取れません: %s", path)
		}
		result = append(result, Pair{lines[0], lines[1], lines[2]})
	}
	slices.SortFunc(result, func(a, b Pair) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return result, nil
}

// SavePair は名前・左右フォルダを保存する（上限・排他制御付き）。
func SavePair(dir, name, left, right string) error {
	key, err := pairKey(name)
	if err != nil {
		return err
	}
	if !isDir(left) || !isDir(right) {
		return common.Errorf("保存するフォルダが見つかりません")
	}
	if containsControl(left) || containsControl(right) {
		return common.Errorf("フォルダ名に使用できない文字があります")
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}

	namePtr, err := windows.UTF16PtrFromString(`Local\yazipane-pairs`)
	if err != nil {
		return err
	}
	h, err := windows.CreateMutex(nil, false, namePtr)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)

	const waitAbandoned = 0x80
	ret, waitErr := windows.WaitForSingleObject(h, 10000)
	owned := waitErr == nil && (ret == 0 || ret == waitAbandoned)
	if !owned {
		return common.Errorf("保存を待ちきれませんでした")
	}
	defer windows.ReleaseMutex(h)

	path := filepath.Join(dir, key)
	if !fileExists(path) {
		existing, err := ListPairs(dir)
		if err != nil {
			return err
		}
		if len(existing) >= MaxPairs {
			return common.Errorf("保存できる組は %d 件までです", MaxPairs)
		}
	}
	tmp := filepath.Join(dir, randomHex()+".tmp")
	content := strings.Join([]string{name, left, right}, "\n") + "\n"
	if err := os.WriteFile(tmp, []byte(content), 0o666); err != nil {
		return err
	}
	defer os.Remove(tmp)
	return os.Rename(tmp, path)
}

// DeletePair は保存された組を削除する。
func DeletePair(dir, name string) error {
	key, err := pairKey(name)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, key)
	if !fileExists(path) {
		return common.Errorf("保存された組が見つかりません")
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	// 履歴の削除に失敗しても、組の削除自体は成功している。
	_ = os.Remove(filepath.Join(dir, "recent", key))
	return nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func randomHex() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
