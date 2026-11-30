package common

import (
	"errors"
	"testing"
	"time"
)

func TestWithNamedMutex_取れたらfnの結果を返す(t *testing.T) {
	want := errors.New("fn")
	err := WithNamedMutex(`Local\yazipane-test-`+t.Name(), time.Second, errors.New("timeout"), func() error { return want })
	if err != want {
		t.Fatalf("got %v", err)
	}
}

func TestWithNamedMutex_取れなければfnを実行しない(t *testing.T) {
	name := `Local\yazipane-test-` + t.Name()
	timeout := errors.New("timeout")
	held := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error)
	// Mutex はスレッドが持ち主になるので、別のゴルーチン（別の OS スレッドになりうる）で持ち続ける
	go func() {
		done <- WithNamedMutex(name, time.Second, timeout, func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	ran := false
	err := WithNamedMutex(name, 50*time.Millisecond, timeout, func() error { ran = true; return nil })
	close(release)
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if err != timeout || ran {
		t.Fatalf("err=%v ran=%v", err, ran)
	}
}
