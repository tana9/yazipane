package commands

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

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
	case len(args) == 1 && (args[0] == "list" || args[0] == "list-recent"), len(args) == 2 && args[0] == "list":
		pairs, skipped, err := readPairs(dir)
		if err != nil {
			return writeCommandErr(err)
		}
		if skipped > 0 {
			// 一覧は出せるので終了コードは 0 のまま、標準エラー出力で知らせる（yazi 側が警告として通知する）
			fmt.Fprintf(errOut, "読めない組のファイルが %d 件あるため、一覧から除きました: %s", skipped, dir)
		}
		if args[0] == "list-recent" {
			sortRecentPairs(dir, pairs)
		}
		if len(args) == 2 {
			pairs = filterPairs(pairs, args[1])
		}
		for _, p := range pairs {
			fmt.Fprintf(os.Stdout, "%s\t%s\t%s\n", p.Name, p.Left, p.Right)
		}
		return 0
	case len(args) == 2 && args[0] == "exists":
		found, err := PairExists(dir, args[1])
		if err != nil {
			return writeCommandErr(err)
		}
		if found {
			fmt.Fprintln(os.Stdout, "yes")
		} else {
			fmt.Fprintln(os.Stdout, "no")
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
		return writeCommandErr(common.Errorf("使い方: --pairs list [<名前の一部>] | list-recent | exists <名前> | save <名前> <左> <右> | delete <名前> | used <名前>"))
	}
}

// filterPairs は名前に query を含む組を返す。保存するときと同じく、大文字・小文字（全角の英字なども）は区別しない。
func filterPairs(pairs []Pair, query string) []Pair {
	query = strings.ToLower(query)
	return slices.DeleteFunc(pairs, func(p Pair) bool {
		return !strings.Contains(strings.ToLower(p.Name), query)
	})
}

// sortRecentPairs は使った時刻が新しい順にする。同時刻・未使用は名前順のまま。
func sortRecentPairs(dir string, pairs []Pair) {
	times := make(map[string]time.Time, len(pairs))
	for _, pair := range pairs {
		key, err := pairKey(pair.Name)
		if err != nil {
			continue
		}
		// まだ移していない旧版のファイルの履歴も見る
		for _, k := range []string{key, hashPairName(pair.Name)} {
			if info, err := os.Stat(filepath.Join(dir, "recent", k)); err == nil {
				times[pair.Name] = info.ModTime()
				break
			}
		}
	}
	slices.SortStableFunc(pairs, func(a, b Pair) int {
		return times[b.Name].Compare(times[a.Name])
	})
}

// MarkPairUsed は組の内容を変えずに、復元を指示した時刻を記録する。
func MarkPairUsed(dir, name string) error {
	if _, err := pairKey(name); err != nil {
		return err
	}
	return withPairsLock(func() error {
		key, err := pairFile(dir, name)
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
	})
}

// withPairsLock は保存先を書き換える操作を、ほかの yazipane のプロセスと排他して行う。
func withPairsLock(fn func() error) error {
	return common.WithNamedMutex(`Local\yazipane-pairs`, 10*time.Second, common.Errorf("保存を待ちきれませんでした"), fn)
}

// errOut はエラーの書き先。テストでは出力が test の結果に混ざらないよう差し替える。
var errOut io.Writer = os.Stderr

// writeErr はエラーを標準エラー出力に書く（改行なし。yazi 側が stderr をそのまま通知に使う）。
func writeErr(err error) {
	fmt.Fprint(errOut, err.Error())
}

// writeCommandErr はエラーを書いて 1 を返す（サブコマンドの一般的な異常終了コード）。
// 1 以外の終了コードを返したい場合は writeErr を直接使う。
func writeCommandErr(err error) int {
	writeErr(err)
	return 1
}

// pairKey は組を保存するファイル名。一覧の並び順や絞り込みと同じく、名前の大文字・小文字は区別しない
// （"Work" で保存すると "work" の組を上書きする）。
func pairKey(name string) (string, error) {
	if strings.TrimSpace(name) == "" || len([]rune(name)) > 80 || containsControl(name) {
		return "", common.Errorf("名前は 1〜80 文字で入力してください")
	}
	return hashPairName(strings.ToLower(name)), nil
}

// hashPairName は名前からファイル名を作る。旧版は名前をそのまま（大文字・小文字を区別して）渡していた。
func hashPairName(name string) string {
	sum := sha256.Sum256([]byte(name))
	return strings.ToUpper(hex.EncodeToString(sum[:])) + ".txt"
}

// pairFile は name の組のファイル名を返す（withPairsLock の中で呼ぶ）。旧版が大文字・小文字を区別して
// 保存したファイルがあれば、今のファイル名へ移してから返す。今のファイル名の組も既にある
// （旧版で大文字・小文字だけが違う組を別に保存していた）場合は、名前が完全に一致する旧版のファイルをそのまま使う。
func pairFile(dir, name string) (string, error) {
	key, err := pairKey(name)
	if err != nil {
		return "", err
	}
	legacy := hashPairName(name)
	if legacy == key || !fileExists(filepath.Join(dir, legacy)) {
		return key, nil
	}
	if fileExists(filepath.Join(dir, key)) {
		return legacy, nil
	}
	if err := os.Rename(filepath.Join(dir, legacy), filepath.Join(dir, key)); err != nil {
		return legacy, nil
	}
	// 履歴も移す（失敗しても組そのものは使える）
	_ = os.Rename(filepath.Join(dir, "recent", legacy), filepath.Join(dir, "recent", key))
	return key, nil
}

func containsControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// PairExists は name の組（名前の大文字・小文字は区別しない）が保存されているかを返す。
// 上書きの確認に使う。yazi の Lua の lower() は ASCII しか小文字にしないので、判定はこちらで行う。
func PairExists(dir, name string) (bool, error) {
	key, err := pairKey(name)
	if err != nil {
		return false, err
	}
	// 旧版が名前をそのまま渡して保存したファイルも、保存すると上書きされる（pairFile）
	return fileExists(filepath.Join(dir, key)) || fileExists(filepath.Join(dir, hashPairName(name))), nil
}

// ListPairs は dir に保存されたフォルダの組を名前の昇順で返す。
// 読めない・形式の合わないファイルは飛ばす（1 つのために一覧・保存・Alt+D の候補がすべて使えなくならないよう）。
// 同じ名前で保存し直せば、そのファイルは置き換わる。
func ListPairs(dir string) ([]Pair, error) {
	pairs, _, err := readPairs(dir)
	return pairs, err
}

// readPairs は ListPairs と同じ一覧と、飛ばしたファイルの数を返す。
func readPairs(dir string) ([]Pair, int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			// 保存先のフォルダがまだ無い（一度も保存していない）のは正常
			return nil, 0, nil
		}
		return nil, 0, err
	}
	skipped := 0
	var result []Pair
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			common.Write(fmt.Sprintf("pairs: 読めないので飛ばす: %s: %v", path, err))
			skipped++
			continue
		}
		lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
		for i := range lines {
			lines[i] = strings.TrimSuffix(lines[i], "\r")
		}
		if len(lines) != 3 || lines[0] == "" || lines[1] == "" || lines[2] == "" {
			common.Write("pairs: 形式が合わないので飛ばす: " + path)
			skipped++
			continue
		}
		result = append(result, Pair{lines[0], lines[1], lines[2]})
	}
	slices.SortFunc(result, func(a, b Pair) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return result, skipped, nil
}

// SavePair は名前・左右フォルダを保存する（上限・排他制御付き）。
func SavePair(dir, name, left, right string) error {
	if _, err := pairKey(name); err != nil {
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

	return withPairsLock(func() error {
		key, err := pairFile(dir, name)
		if err != nil {
			return err
		}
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
	})
}

// DeletePair は保存された組を削除する。
func DeletePair(dir, name string) error {
	if _, err := pairKey(name); err != nil {
		return err
	}
	return withPairsLock(func() error {
		key, err := pairFile(dir, name)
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
	})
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
