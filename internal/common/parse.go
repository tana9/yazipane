package common

import (
	"strconv"
	"strings"
)

// ParseInt32Fields は text を空白区切りの整数として読む。ちょうど count 個の整数でなければ ok=false。
// window.txt / pane-<left|right>.txt のような「1 行・空白区切りの整数」形式の状態ファイルで使う。
func ParseInt32Fields(text string, count int) (nums []int32, ok bool) {
	fields := strings.Fields(text)
	if len(fields) != count {
		return nil, false
	}
	nums = make([]int32, count)
	for i, f := range fields {
		n, err := strconv.ParseInt(f, 10, 32)
		if err != nil {
			return nil, false
		}
		nums[i] = int32(n)
	}
	return nums, true
}
