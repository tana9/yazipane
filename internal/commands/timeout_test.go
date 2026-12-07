package commands

import (
	"errors"
	"testing"
	"time"
)

func TestRunWithTimeout_結果とエラーを返す(t *testing.T) {
	got, timedOut, err := runWithTimeout(time.Second, func() (int, error) { return 42, nil })
	if got != 42 || timedOut || err != nil {
		t.Fatalf("got %d, %v, %v", got, timedOut, err)
	}
	want := errors.New("失敗")
	if _, _, err := runWithTimeout(time.Second, func() (int, error) { return 0, want }); err != want {
		t.Fatalf("err %v", err)
	}
}

func TestRunWithTimeout_時間切れなら待たずに戻る(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	_, timedOut, err := runWithTimeout(10*time.Millisecond, func() (int, error) {
		<-release
		return 1, nil
	})
	if !timedOut || err != nil {
		t.Fatalf("timedOut %v, err %v", timedOut, err)
	}
}

func TestRunWithTimeout_panicをエラーにする(t *testing.T) {
	_, timedOut, err := runWithTimeout(time.Second, func() (int, error) { panic("壊れた") })
	if timedOut || err == nil {
		t.Fatalf("timedOut %v, err %v", timedOut, err)
	}
}
