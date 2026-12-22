package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/cluster"
)

// 426 认成协议版本被拒：新主控回的 JSON 取出码与双方版本；旧主控回的一句文字照样认出，码为空、原文留在 Detail。
// 对照：500 不是协议问题
func TestUnexpectedStatusError_ProtocolRejection(t *testing.T) {
	newBody, _ := json.Marshal(agentproto.Rejection{Code: agentproto.CodeTooOld, AgentVersion: 1, MinVersion: 2, MasterVersion: 3})
	for _, c := range []struct {
		name     string
		status   int
		body     string
		protocol bool
		wantCode string
	}{
		{"新主控", http.StatusUpgradeRequired, string(newBody), true, agentproto.CodeTooOld},
		{"旧主控", http.StatusUpgradeRequired, `agent protocol "" not supported, master speaks 1`, true, ""},
		{"服务端错误", http.StatusInternalServerError, "boom", false, ""},
	} {
		rec := httptest.NewRecorder()
		rec.WriteHeader(c.status)
		rec.WriteString(c.body)
		err := unexpectedStatusError(rec.Result())
		if IsProtocolRejection(err) != c.protocol {
			t.Errorf("%s: IsProtocolRejection = %v, want %v（%v）", c.name, !c.protocol, c.protocol, err)
			continue
		}
		var rejected *ProtocolRejectedError
		if c.protocol && (!errors.As(err, &rejected) || rejected.Rejection.Code != c.wantCode) {
			t.Errorf("%s: err = %#v", c.name, err)
		}
		if c.name == "新主控" && (rejected.Rejection.AgentVersion != 1 || rejected.Rejection.MinVersion != 2 || rejected.Rejection.MasterVersion != 3) {
			t.Errorf("版本没取出来：%+v", rejected.Rejection)
		}
		if c.name == "旧主控" && rejected.Detail == "" {
			t.Error("旧主控的原文应留在 Detail")
		}
	}
}

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time          { return c.now }
func (c *fakeClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

var errProtocolForTest = &ProtocolRejectedError{Rejection: agentproto.Rejection{Code: agentproto.CodeTooOld}}

// 被拒后停 30 秒，到点再试仍被拒翻倍（60、120 … 最长 10 分钟）；暂停中 ready 返回 ErrProtocolHold；
// 发成功后恢复，下一次被拒又从 30 秒起
func TestProtocolHold_Backoff(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	h := &protocolHold{now: clock.Now}

	if err := h.ready(); err != nil {
		t.Fatalf("开始时不该暂停：%v", err)
	}
	wantDelays := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute}
	for i, want := range wantDelays {
		change := h.observe(errProtocolForTest)
		wantEvent := holdExtended
		if i == 0 {
			wantEvent = holdStarted
		}
		if change.event != wantEvent || change.delay != want || change.rejects != i+1 {
			t.Fatalf("第 %d 次被拒：%+v, want event=%d delay=%v rejects=%d", i+1, change, wantEvent, want, i+1)
		}
		clock.Advance(want - time.Second)
		if !errors.Is(h.ready(), ErrProtocolHold) {
			t.Fatalf("第 %d 次被拒后 %v 还应暂停", i+1, want-time.Second)
		}
		clock.Advance(time.Second)
		if err := h.ready(); err != nil {
			t.Fatalf("第 %d 次被拒后到点应放行：%v", i+1, err)
		}
	}

	if change := h.observe(nil); change.event != holdLifted {
		t.Fatalf("发成功后 = %+v, want holdLifted", change)
	}
	if change := h.observe(nil); change.event != holdNone {
		t.Errorf("没被拒时发成功不该再报恢复：%+v", change)
	}
	if change := h.observe(errProtocolForTest); change.event != holdStarted || change.delay != 30*time.Second {
		t.Errorf("恢复后再被拒应从 30 秒起：%+v", change)
	}
}

// 几条通道同时被拒：只有第一条开始暂停（记一条），其余的不加长、不记；网络错误等不是协议问题，不暂停（对照）
func TestProtocolHold_ConcurrentAndOtherErrors(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	h := &protocolHold{now: clock.Now}
	if change := h.observe(errors.New("connection refused")); change.event != holdNone {
		t.Fatalf("网络错误不该暂停：%+v", change)
	}
	if err := h.ready(); err != nil {
		t.Fatalf("网络错误后不该暂停：%v", err)
	}
	if change := h.observe(errProtocolForTest); change.event != holdStarted {
		t.Fatalf("第一条被拒：%+v", change)
	}
	for i := 0; i < 3; i++ {
		if change := h.observe(errProtocolForTest); change.event != holdNone {
			t.Errorf("同时被拒的第 %d 条：%+v, want holdNone", i+2, change)
		}
	}
	clock.Advance(29 * time.Second)
	if !errors.Is(h.ready(), ErrProtocolHold) {
		t.Error("同时被拒不该把暂停清掉")
	}
}

// 走真的网关：主控回 426 之后，各条通道在暂停期间都不再发（主控只收到一次），到点再发；主控改为接受后恢复
func TestProtocolHoldGateway_PausesAllChannels(t *testing.T) {
	var hits atomic.Int32
	var accept atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if accept.Load() {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUpgradeRequired)
		json.NewEncoder(w).Encode(agentproto.Rejection{Code: agentproto.CodeTooOld, AgentVersion: 1, MinVersion: 2, MasterVersion: 2})
	}))
	defer server.Close()

	clock := &fakeClock{now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	g := withProtocolHold(newTestGateway(server.URL), clock.Now)
	ctx := context.Background()

	if err := g.Heartbeat(ctx); !IsProtocolRejection(err) || errors.Is(err, ErrProtocolHold) {
		t.Fatalf("第一次应是主控的拒绝：%v", err)
	}
	if err := g.PushSnapshot(ctx, &cluster.ClusterSnapshot{}); !errors.Is(err, ErrProtocolHold) {
		t.Errorf("暂停中推快照：%v, want ErrProtocolHold", err)
	}
	if _, err := g.PollCommands(ctx, "ops"); !errors.Is(err, ErrProtocolHold) {
		t.Errorf("暂停中拉指令：%v, want ErrProtocolHold", err)
	}
	if _, err := g.GetProbeTargets(ctx); !errors.Is(err, ErrProtocolHold) {
		t.Errorf("暂停中拉探测配置：%v, want ErrProtocolHold", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("暂停期间主控收到 %d 次，want 1", got)
	}

	clock.Advance(protocolHoldFirst)
	accept.Store(true)
	if err := g.Heartbeat(ctx); err != nil {
		t.Fatalf("到点重试、主控已接受：%v", err)
	}
	if err := g.PushSnapshot(ctx, &cluster.ClusterSnapshot{}); err != nil {
		t.Errorf("恢复后推快照：%v", err)
	}
	if got := hits.Load(); got != 3 {
		t.Errorf("主控共收到 %d 次，want 3", got)
	}
}
