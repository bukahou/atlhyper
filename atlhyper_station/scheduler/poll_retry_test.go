package scheduler

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// 主控停一会儿再起来（换版）：不论停了多久，起来之后最多隔 5 秒就来取指令——在那之前，页面上要经 Station 查的都在等
func TestPollRetry_BackSoonAfterMasterRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newPollRetry(100 * time.Millisecond)
		began, longest := time.Now(), time.Duration(0)
		for time.Since(began) < 2*time.Minute {
			at := time.Now()
			if !r.wait(t.Context(), "ops", errors.New("connection refused")) {
				t.Fatal("没有取消却不再试了")
			}
			longest = max(longest, time.Since(at))
		}
		if longest > 5*time.Second || longest < time.Second {
			t.Errorf("连续失败时最长隔 %v 才再试", longest)
		}
		at := time.Now()
		r.wait(t.Context(), "ops", nil)
		if got := time.Since(at); got != 100*time.Millisecond {
			t.Errorf("恢复之后隔 %v", got)
		}
	})
}
