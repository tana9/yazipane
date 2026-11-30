package commands

import "testing"

func TestDragResult_ドロップ結果を判定する(t *testing.T) {
	tests := []struct {
		name    string
		hr      int32
		effect  uint32
		result  string
		code    int
		wantErr bool
	}{
		{"コピー", dragDropSDrop, dropEffectCopy, "copy", 0, false},
		{"リンクとスクロール", dragDropSDrop, dropEffectLink | 0x80000000, "link", 0, false},
		{"受け取り不可", dragDropSDrop, 0, "", 4, false},
		{"キャンセル", 0x40101, 0, "", 4, false},
		{"失敗", -2147467259, 0, "", 1, true},
		{"許可していない移動", dragDropSDrop, dropEffectMove, "", 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, code, err := dragResult(tt.hr, tt.effect)
			if result != tt.result || code != tt.code || (err != nil) != tt.wantErr {
				t.Fatalf("dragResult() = %q, %d, %v", result, code, err)
			}
		})
	}
}
