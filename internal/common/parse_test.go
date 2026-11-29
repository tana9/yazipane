package common

import "testing"

func TestParseInt32Fields_正しい個数の整数を読む(t *testing.T) {
	nums, ok := ParseInt32Fields("1 2 3", 3)
	if !ok {
		t.Fatal("ok = false, want true")
	}
	want := []int32{1, 2, 3}
	for i, n := range want {
		if nums[i] != n {
			t.Fatalf("nums[%d] = %d, want %d", i, nums[i], n)
		}
	}
}

func TestParseInt32Fields_負の数も読む(t *testing.T) {
	nums, ok := ParseInt32Fields("-10 0 20", 3)
	if !ok || nums[0] != -10 {
		t.Fatalf("got %v, %v", nums, ok)
	}
}

func TestParseInt32Fields_個数が違えば読めない(t *testing.T) {
	if _, ok := ParseInt32Fields("1 2 3", 5); ok {
		t.Fatal("ok = true, want false")
	}
}

func TestParseInt32Fields_数字でなければ読めない(t *testing.T) {
	if _, ok := ParseInt32Fields("1 abc 3", 3); ok {
		t.Fatal("ok = true, want false")
	}
}

func TestParseInt32Fields_空行は0個として扱う(t *testing.T) {
	if _, ok := ParseInt32Fields("", 0); !ok {
		t.Fatal("ok = false, want true")
	}
	if _, ok := ParseInt32Fields("", 1); ok {
		t.Fatal("ok = true, want false")
	}
}
