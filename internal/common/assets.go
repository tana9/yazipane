package common

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// Read は fsys の "assets/..." パスのファイルを読む（exe に埋め込んだアセット用）。
func Read(fsys fs.FS, name string) ([]byte, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, fmt.Errorf("埋め込みリソースがありません: %s", name)
	}
	return data, nil
}

// Extract は root（例: "assets/yazi/plugins"）以下の埋め込みファイルを dst に書き出す。
func Extract(fsys fs.FS, root, dst string) error {
	prefix := strings.TrimSuffix(root, "/") + "/"
	return fs.WalkDir(fsys, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(path, prefix)
		return WriteIfChanged(filepath.Join(dst, filepath.FromSlash(rel)), data)
	})
}
