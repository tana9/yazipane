package commands

import (
	"bufio"
	"io"
	"strings"

	"github.com/tana9/yazipane/internal/common"
)

// stdinPathsFlag が最後の引数なら、残りのパスを標準入力から読む。
// 選択した項目が多いと、Windows のコマンドラインの上限（約 32,000 文字）を超えて起動できないため。
const stdinPathsFlag = "--paths-from-stdin"

// ExpandStdinPaths は args の最後が --paths-from-stdin なら、標準入力のパスに置き換えて返す。
// 形式は UTF-8 で 1 行に 1 つ、最後は空行。空行が無ければ途中で切れているので、一部だけを処理しないようエラーにする。
func ExpandStdinPaths(args []string, stdin io.Reader) ([]string, error) {
	if len(args) == 0 || args[len(args)-1] != stdinPathsFlag {
		return args, nil
	}
	expanded := append([]string{}, args[:len(args)-1]...)
	r := bufio.NewReader(stdin)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, common.Errorf("対象のパスの一覧を最後まで受け取れませんでした")
		}
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			return expanded, nil
		}
		expanded = append(expanded, line)
	}
}
