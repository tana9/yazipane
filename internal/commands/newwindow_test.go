package commands

import (
	"testing"
	"time"
)

func TestWaitReady_ウィンドウが出るまで待つ(t *testing.T) {
	calls := 0
	ready := func() bool { calls++; return calls == 3 }
	if !waitReady(ready, make(chan struct{}), 10*time.Second, time.Millisecond) {
		t.Fatal("ウィンドウが出たのに失敗になった")
	}
}

func TestWaitReady_起動したものが先に終わったら失敗(t *testing.T) {
	exited := make(chan struct{})
	close(exited)
	if waitReady(func() bool { return false }, exited, 10*time.Second, time.Hour) {
		t.Fatal("終了したのに成功になった")
	}
}

func TestWaitReady_時間切れなら失敗(t *testing.T) {
	if waitReady(func() bool { return false }, make(chan struct{}), time.Millisecond, time.Hour) {
		t.Fatal("時間切れなのに成功になった")
	}
}

func TestRestart_フォルダが2つでなければ起動しない(t *testing.T) {
	if code := Restart([]string{`C:\`}); code == 0 {
		t.Fatal("引数が足りないのに成功になった")
	}
}
