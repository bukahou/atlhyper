package source

import (
	"sync/atomic"
	"testing"
	"time"
)

// 起来就先跑一次；起两次只有一个在跑；停两次没关系；停了之后不再跑，能再起
func TestPeriodicRun(t *testing.T) {
	var p periodicRun
	if err := p.Stop(); err != nil {
		t.Errorf("没起来就停：%v", err)
	}
	var rounds atomic.Int32
	ran := make(chan struct{}, 8)
	check := func() { rounds.Add(1); ran <- struct{}{} }
	waitRound := func() {
		t.Helper()
		select {
		case <-ran:
		case <-time.After(5 * time.Second):
			t.Fatal("没有跑")
		}
	}
	for range 2 {
		if !p.start(time.Hour, check) {
			t.Fatal("没在跑时要起得来")
		}
		waitRound()
		if p.start(time.Hour, check) {
			t.Error("已经在跑，不再起")
		}
		for range 2 {
			if err := p.Stop(); err != nil {
				t.Errorf("停：%v", err)
			}
		}
	}
	if got := rounds.Load(); got != 2 {
		t.Errorf("跑了 %d 轮，要 2 轮", got)
	}
}
