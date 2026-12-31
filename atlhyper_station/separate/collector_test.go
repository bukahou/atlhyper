package separate

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// fake 记着每一份是照什么起的；fail 里的起来就退出
type fake struct {
	mu      sync.Mutex
	config  string
	unread  error
	started []string
	running int
	most    int
	slow    time.Duration // 停要多久
	fail    map[string]bool
}

func (f *fake) set(config string, unread error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.config, f.unread = config, unread
}

func (f *fake) starts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.started...)
}

func (f *fake) keep(t *testing.T, ready func() bool) (stop func()) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Collector{
			Name: "test", Ready: ready,
			Config: func() ([]byte, error) { f.mu.Lock(); defer f.mu.Unlock(); return []byte(f.config), f.unread },
			Start: func(ctx context.Context, config []byte) error {
				f.mu.Lock()
				f.started = append(f.started, string(config))
				f.running++
				f.most = max(f.most, f.running)
				fails := f.fail[string(config)]
				f.mu.Unlock()
				defer func() { f.mu.Lock(); f.running--; f.mu.Unlock() }()
				if fails {
					return errors.New("起不来")
				}
				<-ctx.Done()
				time.Sleep(f.slow)
				return nil
			},
		}.Keep(ctx)
	}()
	return func() { cancel(); <-done }
}

func expect(t *testing.T, f *fake, what string, want ...string) {
	t.Helper()
	got := f.starts()
	if len(got) != len(want) {
		t.Fatalf("%s：起过 %q，应当是 %q", what, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s：起过 %q，应当是 %q", what, got, want)
		}
	}
}

func TestKeep_RestartsOnlyWhenTheConfigChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fake{config: "一", slow: 3 * time.Minute}
		var ready sync.Mutex
		ready.Lock()
		stop := f.keep(t, func() bool {
			if ready.TryLock() {
				ready.Unlock()
				return true
			}
			return false
		})
		time.Sleep(time.Minute)
		expect(t, f, "还不能起")
		ready.Unlock()
		time.Sleep(time.Hour)
		expect(t, f, "没有换过", "一")
		f.set("二", errors.New("少读了一个文件"))
		time.Sleep(10 * time.Minute)
		expect(t, f, "没有读全的先照旧", "一")
		if f.running != 1 {
			t.Error("没有读全时把正在跑的停了")
		}
		f.set("二", nil)
		time.Sleep(2 * time.Minute)
		expect(t, f, "前一份没有停完不起下一份", "一")
		time.Sleep(2 * time.Minute)
		expect(t, f, "换了", "一", "二")
		stop()
		if f.running != 0 || f.most != 1 {
			t.Errorf("停完之后还有 %d 份在跑，同时跑过 %d 份", f.running, f.most)
		}
	})
}

func TestKeep_TriesAgainAfterItFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fake{config: "坏的", unread: errors.New("少读了一个文件"), fail: map[string]bool{"坏的": true}}
		stop := f.keep(t, nil)
		time.Sleep(time.Second)
		f.set("坏的", nil)
		expect(t, f, "一来就没有读全：先用得上的", "坏的")
		time.Sleep(5 * time.Minute)
		if n := len(f.starts()); n < 5 || n > 9 {
			t.Errorf("五分钟里起了 %d 次，应当越隔越久、最多隔一分钟", n)
		}
		f.set("好的", nil)
		time.Sleep(lookEvery + time.Second)
		if got := f.starts(); got[len(got)-1] != "好的" {
			t.Errorf("换了设置不用等满再起：%q", got)
		}
		stop()
	})
}
