package accountmail

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func after(d time.Duration) func() time.Duration { return func() time.Duration { return d } }

// 等够了才开始；等的时候不占「同时做几件」的位置，别人在等不耽误该马上做的；带着请求里的东西，不随请求取消
func TestLaterUnhurried_WaitsWithoutTakingASlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBackground(after(3 * time.Second))
		request, cancel := context.WithCancel(context.WithValue(t.Context(), letterKey{}, letter{kind: AddEmail}))
		started := make(chan error, 1)
		b.LaterUnhurried(request, "t", func(ctx context.Context) error {
			if l, _ := ctx.Value(letterKey{}).(letter); l.kind != AddEmail {
				t.Error("请求里带着的东西丢了")
			}
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) != jobTimeout {
				t.Error("等的时间不该算进做的时限")
			}
			started <- ctx.Err()
			return nil
		})
		cancel()
		for range maxInBackground * 2 {
			b.LaterUnhurried(t.Context(), "t", func(context.Context) error { return nil })
		}
		done := false
		b.Later(t.Context(), "t", func(context.Context) error { done = true; return nil })
		synctest.Wait()
		if !done {
			t.Error("别人在等，该马上做的也没做")
		}
		time.Sleep(2999 * time.Millisecond)
		synctest.Wait()
		if len(started) != 0 {
			t.Error("没等够就开始了")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if len(started) != 1 || <-started != nil {
			t.Error("等够了该开始，不随请求取消")
		}
	})
}

// 停机：还在等的不再等，马上做，做完才算完；之后再来的也不等
func TestLaterUnhurried_ShutdownDoesNotWaitOutTheDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBackground(after(time.Hour))
		ran := 0
		for range 2 {
			b.LaterUnhurried(t.Context(), "t", func(context.Context) error { ran++; return nil })
			begun := time.Now()
			if err := b.Wait(t.Context()); err != nil || time.Since(begun) != 0 {
				t.Errorf("%v，等了 %v", err, time.Since(begun))
			}
		}
		if ran != 2 {
			t.Errorf("该都做完，做了 %d 件", ran)
		}
	})
}

// 等着的也有上限，满了丢掉这一件，不让请求等
func TestLaterUnhurried_WaitingIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBackground(after(time.Second))
		ran := make(chan struct{}, maxWaiting+10)
		for range maxWaiting + 10 {
			b.LaterUnhurried(t.Context(), "t", func(context.Context) error { ran <- struct{}{}; return nil })
		}
		if err := b.Wait(t.Context()); err != nil || len(ran) != maxWaiting {
			t.Errorf("做了 %d 件，应为 %d：%v", len(ran), maxWaiting, err)
		}
	})
}

// 默认等多久：1 到 5 秒之间，每次不一样，页面说的「隔多久能再寄」照最长的算
func TestUnhurriedDelay(t *testing.T) {
	seen := map[time.Duration]bool{}
	for range 1000 {
		d := unhurriedDelay()
		if d < time.Second || d >= MaxDelay || MaxDelay != 5*time.Second {
			t.Fatal(d)
		}
		seen[d.Truncate(time.Second)] = true
	}
	if len(seen) != 4 {
		t.Errorf("该散在 1–5 秒里：%v", seen)
	}
}
