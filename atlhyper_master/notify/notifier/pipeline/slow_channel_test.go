package pipeline

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/channel"
	"AtlHyper/atlhyper_master/store/database"
)

// slowSender 指定的接收人一直发不完，直到放行；记下每个接收人收到的先后与同时在发的个数
type slowSender struct {
	stuck map[int64]chan struct{} // 接收人 → 放行

	mu        sync.Mutex
	got       map[int64][]string
	perPerson map[int64]int
	overlap   bool // 同一个接收人同时在发两条
	running   atomic.Int32
	maxAtOnce atomic.Int32
}

func (s *slowSender) Send(ctx context.Context, receiver *database.NotifyReceiver, msg *channel.Message) error {
	n := s.running.Add(1)
	defer s.running.Add(-1)
	for m := s.maxAtOnce.Load(); n > m && !s.maxAtOnce.CompareAndSwap(m, n); m = s.maxAtOnce.Load() {
	}
	s.mu.Lock()
	s.perPerson[receiver.ID]++
	s.overlap = s.overlap || s.perPerson[receiver.ID] > 1
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.perPerson[receiver.ID]--
		s.mu.Unlock()
	}()
	if wait := s.stuck[receiver.ID]; wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got[receiver.ID] = append(s.got[receiver.ID], msg.Subject+msg.Body)
	return nil
}

func (s *slowSender) received(id int64) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.got[id]...)
}

func runningPipeline(t *testing.T, h *harness, sender *slowSender) {
	t.Helper()
	sender.got, sender.perPerson = map[int64][]string{}, map[int64]int{}
	h.setPolicy(func(p *database.NotifyPolicy) { p.GroupWaitSeconds = 0 })
	h.p = NewAlertPipeline(Config{Repos: h.p.repos, Sender: sender, Renderer: h.p.renderer, Now: time.Now, TickInterval: 5 * time.Millisecond})
	if err := h.p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.p.Stop)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("等不到：%s", what)
		}
	}
}

// 一个渠道卡住（单次上限 45 秒）时，之后的告警照样马上发给别的接收人；卡住的那个放行后按先后收到，一次一条
func TestSlowChannelDoesNotHoldOthers(t *testing.T) {
	h := newHarness(t)
	slow, fast := h.addReceiver("慢的频道"), h.addReceiver("值班频道")
	release := make(chan struct{})
	sender := &slowSender{stuck: map[int64]chan struct{}{slow: release}}
	runningPipeline(t, h, sender)

	const alerts = 4
	for i := range alerts {
		start := time.Now()
		h.p.Submit(incidentAlert(fmt.Sprintf("api-%d", i), fmt.Sprintf("cluster-%d", i), alert.SeverityHigh))
		waitFor(t, fmt.Sprintf("第 %d 条发给没卡住的那个", i+1), func() bool { return len(sender.received(fast)) == i+1 })
		t.Logf("另一个渠道卡着时，第 %d 条用了 %v", i+1, time.Since(start).Round(time.Millisecond))
	}
	if n := len(sender.received(slow)); n != 0 {
		t.Fatalf("卡住的那个应还没收到：%d", n)
	}
	close(release)
	waitFor(t, "卡住的那个补齐", func() bool { return len(sender.received(slow)) == alerts })
	for i, text := range sender.received(slow) {
		if !strings.Contains(text, fmt.Sprintf("cluster-%d", i)) {
			t.Errorf("第 %d 条收到的是别的：%s", i+1, text)
		}
	}
	if sender.overlap {
		t.Error("同一个接收人同时在发两条")
	}
}

// 同时在发的有上限
func TestSendConcurrencyIsBounded(t *testing.T) {
	h := newHarness(t)
	release := make(chan struct{})
	sender := &slowSender{stuck: map[int64]chan struct{}{}}
	const receivers = defaultSendConcurrency + 5
	for i := range receivers {
		sender.stuck[h.addReceiver(fmt.Sprintf("频道 %d", i))] = release
	}
	runningPipeline(t, h, sender)
	h.p.Submit(incidentAlert("api", "prod", alert.SeverityHigh))
	waitFor(t, "发满", func() bool { return sender.running.Load() == defaultSendConcurrency })
	time.Sleep(30 * time.Millisecond)
	if got := sender.maxAtOnce.Load(); got != defaultSendConcurrency {
		t.Errorf("同时在发 %d 条，上限 %d", got, defaultSendConcurrency)
	}
	close(release)
	waitFor(t, "全部发完", func() bool {
		sender.mu.Lock()
		defer sender.mu.Unlock()
		return len(sender.got) == receivers
	})
}

// 停机：正在发的等它发完并记下结果，不再开始新的；发不完的到时限打断，记成失败，重启后接着发
func TestStopFinishesInFlightSends(t *testing.T) {
	h := newHarness(t)
	id := h.addReceiver("慢的频道")
	release := make(chan struct{})
	sender := &slowSender{stuck: map[int64]chan struct{}{id: release}}
	runningPipeline(t, h, sender)
	first := incidentAlert("api", "prod", alert.SeverityHigh)
	h.p.Submit(first)
	waitFor(t, "开始发", func() bool { return sender.running.Load() == 1 })
	time.AfterFunc(50*time.Millisecond, func() { close(release) })
	h.p.Stop()
	if got := h.deliveries(first.Fingerprint); len(got) != 1 || got[0].Status != database.NotifyDeliverySuccess {
		t.Errorf("停机前发完的应记成功：%+v", got)
	}

	h = newHarness(t)
	id = h.addReceiver("一直不回的频道")
	sender = &slowSender{stuck: map[int64]chan struct{}{id: make(chan struct{})}}
	runningPipeline(t, h, sender)
	h.p.stopGrace = 30 * time.Millisecond
	h.p.Submit(first)
	waitFor(t, "开始发", func() bool { return sender.running.Load() == 1 })
	start := time.Now()
	h.p.Stop()
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("停机等了 %v", took)
	}
	got := h.deliveries(first.Fingerprint)
	if len(got) != 1 || got[0].Status != database.NotifyDeliveryFailed || got[0].NextAttemptAt == nil {
		t.Errorf("打断的应记失败、留着重启后再发：%+v", got)
	}
}
