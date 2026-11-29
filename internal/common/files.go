package common

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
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
	return os.WriteFile(path, data, 0o666)
}

// SyncDir は src の内容を dst にコピーし、src に無いものを dst から消す。
func SyncDir(src, dst string) error {
	if info, err := os.Stat(dst); err == nil && !info.IsDir() {
		if err := os.Remove(dst); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dst, 0o777); err != nil {
		return err
	}

	seen := map[string]struct{}{}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == src {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		seen[strings.ToLower(rel)] = struct{}{}
		outPath := filepath.Join(dst, rel)
		// 同じ名前でもファイル / フォルダの種類が違うものが dst に残っていたら、先に消す
		// （そのままでは書き込みに失敗し、生成先を手で消すまで毎回起動できなくなる）
		if d.IsDir() {
			if info, err := os.Stat(outPath); err == nil && !info.IsDir() {
				if err := os.Remove(outPath); err != nil {
					return err
				}
			}
			return os.MkdirAll(outPath, 0o777)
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
		return WriteIfChanged(outPath, data)
	})
	if err != nil {
		return err
	}

	var staleFiles []string
	err = filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dst || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dst, p)
		if err != nil {
			return err
		}
		if _, ok := seen[strings.ToLower(rel)]; !ok {
			staleFiles = append(staleFiles, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range staleFiles {
		if err := os.Remove(p); err != nil {
			return err
		}
	}

	// 深い階層から消す
	var staleDirs []string
	err = filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dst || !d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dst, p)
		if err != nil {
			return err
		}
		if _, ok := seen[strings.ToLower(rel)]; !ok {
			staleDirs = append(staleDirs, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Slice(staleDirs, func(i, j int) bool { return len(staleDirs[i]) > len(staleDirs[j]) })
	for _, p := range staleDirs {
		if _, err := os.Stat(p); err == nil {
			if err := os.RemoveAll(p); err != nil {
				return err
			}
		}
	}
	return nil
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
