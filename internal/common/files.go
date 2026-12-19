package common

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// WriteIfChanged は内容が変わったときだけ書き込む。
func WriteIfChanged(path string, data []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".yazipane-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// IsBrokenLink は、path を os.Stat したときの err がリンク先の無いリンクによるものかを返す。
func IsBrokenLink(path string, err error) bool {
	if !os.IsNotExist(err) {
		return false
	}
	_, err = os.Lstat(path)
	return err == nil
}

// SyncDir は src の内容を dst にコピーし、src に無いものを dst から消す。
// 中にあるリンク先の無いリンクは、無いものとして飛ばし、そのパスを broken で返す。
func SyncDir(src, dst string) (broken []string, err error) {
	if info, err := os.Stat(dst); err == nil && !info.IsDir() {
		if err := os.Remove(dst); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dst, 0o777); err != nil {
		return nil, err
	}

	seen := map[string]struct{}{}
	var copyDir func(string, string, []os.FileInfo) error
	copyDir = func(dir, relative string, ancestors []os.FileInfo) error {
		info, err := os.Stat(dir)
		if err != nil {
			return err
		}
		for _, ancestor := range ancestors {
			if os.SameFile(info, ancestor) {
				return fmt.Errorf("循環するリンクがあります: %s", dir)
			}
		}
		ancestors = append(ancestors, info)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, d := range entries {
			p := filepath.Join(dir, d.Name())
			rel := filepath.Join(relative, d.Name())
			info, err := os.Stat(p)
			if IsBrokenLink(p, err) {
				broken = append(broken, p)
				continue
			}
			if err != nil {
				return err
			}
			seen[strings.ToLower(rel)] = struct{}{}
			outPath := filepath.Join(dst, rel)
			// 同じ名前でもファイル / フォルダの種類が違うものが dst に残っていたら、先に消す
			// （そのままでは書き込みに失敗し、生成先を手で消すまで毎回起動できなくなる）
			if info.IsDir() {
				if info, err := os.Stat(outPath); err == nil && !info.IsDir() {
					if err := os.Remove(outPath); err != nil {
						return err
					}
				}
				if err := os.MkdirAll(outPath, 0o777); err != nil {
					return err
				}
				if err := copyDir(p, rel, ancestors); err != nil {
					return err
				}
				continue
			}
			if info, err := os.Stat(outPath); err == nil && info.IsDir() {
				if err := os.RemoveAll(outPath); err != nil {
					return err
				}
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if err := WriteIfChanged(outPath, data); err != nil {
				return err
			}
		}
		return nil
	}
	if err := copyDir(src, "", nil); err != nil {
		return nil, err
	}

	var staleFiles, staleDirs []string
	err = filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dst {
			return nil
		}
		rel, err := filepath.Rel(dst, p)
		if err != nil {
			return err
		}
		if _, ok := seen[strings.ToLower(rel)]; !ok {
			if d.IsDir() {
				staleDirs = append(staleDirs, p)
				return filepath.SkipDir
			}
			staleFiles = append(staleFiles, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, p := range staleFiles {
		if err := os.Remove(p); err != nil {
			return nil, err
		}
	}

	// 不要なディレクトリは最上位だけを記録しているため、まとめて消す。
	for _, p := range staleDirs {
		if err := os.RemoveAll(p); err != nil {
			return nil, err
		}
	}
	return broken, nil
}

// SameDir は大文字小文字や区切り文字が異なっても同じフォルダなら true。
func SameDir(a, b string) bool {
	fa, err1 := filepath.Abs(a)
	fb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(fa, fb)
}
