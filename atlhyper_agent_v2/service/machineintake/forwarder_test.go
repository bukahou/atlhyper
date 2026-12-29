package machineintake

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"AtlHyper/model_v3/agentproto"
)

// collector 假的采集器：按请求体里写的状态码回，记下收到的
type collector struct {
	mu  sync.Mutex
	got []string
}

func (c *collector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	c.got = append(c.got, fmt.Sprintf("%s %s %s %s|%s|%s %s", r.URL.Path, r.Header.Get("Content-Type"), r.Header.Get("Content-Encoding"),
		r.Header.Get(HeaderHost), r.Header.Get(HeaderName), r.Header.Get(HeaderID), body))
	c.mu.Unlock()
	status := http.StatusOK
	if code, ok := strings.CutPrefix(string(body), "answer "); ok {
		_, _ = fmt.Sscan(code, &status)
	}
	w.WriteHeader(status)
}

func startCollector(t *testing.T) (*collector, *Forwarder) {
	t.Helper()
	c := &collector{}
	srv := httptest.NewServer(c)
	t.Cleanup(srv.Close)
	return c, NewForwarder(srv.Listener.Addr().String())
}

func batch(id, body string) agentproto.MachineBatch {
	return agentproto.MachineBatch{ID: id, MachineID: "m1", MachineName: "backup-01", Signal: agentproto.SignalMetrics, ContentType: "application/x-protobuf", ContentEncoding: "gzip", Body: []byte(body)}
}

// 原样转交，带上是哪台机器；各批各有各的结果，次序对得上
func TestForward(t *testing.T) {
	c, f := startCollector(t)
	var in []agentproto.MachineBatch
	wants := map[string]string{"200": agentproto.OutcomeStored, "400": agentproto.OutcomeRefused, "404": agentproto.OutcomeRefused, "413": agentproto.OutcomeRefused,
		"500": agentproto.OutcomeRefused, "429": agentproto.OutcomeLater, "502": agentproto.OutcomeLater, "503": agentproto.OutcomeLater, "504": agentproto.OutcomeLater}
	for code := range wants {
		in = append(in, batch(code, "answer "+code))
	}
	for _, r := range f.Forward(t.Context(), in) {
		if r.Outcome != wants[r.ID] {
			t.Errorf("采集器回 %s：%s，要 %s", r.ID, r.Outcome, wants[r.ID])
		}
	}
	if len(c.got) != len(wants) {
		t.Fatalf("交了 %d 批", len(c.got))
	}
	const want = "/v1/metrics application/x-protobuf gzip machine/backup-01|backup-01|m1 answer 200"
	if !strings.Contains(strings.Join(c.got, "\n"), want) {
		t.Errorf("交过去的不是原样：\n%s", strings.Join(c.got, "\n"))
	}
	logs := batch("l", "x")
	logs.Signal = agentproto.SignalLogs
	f.Forward(t.Context(), []agentproto.MachineBatch{logs})
	if !strings.HasPrefix(c.got[len(c.got)-1], "/v1/logs ") {
		t.Errorf("日志交到了 %s", c.got[len(c.got)-1])
	}
}

// 收下过的同一批再来（回执没送到、机器重送）：说收下了，不再交给采集器。没收下的要再交；别的机器一样的内容照交
func TestForward_ResentBatchIsStoredOnce(t *testing.T) {
	c, f := startCollector(t)
	send := func(b agentproto.MachineBatch) (outcome string, delivered bool) {
		before := len(c.got)
		return f.Forward(t.Context(), []agentproto.MachineBatch{b})[0].Outcome, len(c.got) > before
	}
	other := batch("d", "body")
	other.MachineID = "m2"
	for _, tc := range []struct {
		name      string
		batch     agentproto.MachineBatch
		outcome   string
		delivered bool
	}{
		{"第一次", batch("a", "body"), agentproto.OutcomeStored, true},
		{"重送", batch("b", "body"), agentproto.OutcomeStored, false},
		{"另一台一样的内容", other, agentproto.OutcomeStored, true},
		{"没收下", batch("c", "answer 503"), agentproto.OutcomeLater, true},
		{"没收下的再送", batch("c2", "answer 503"), agentproto.OutcomeLater, true},
	} {
		if outcome, delivered := send(tc.batch); outcome != tc.outcome || delivered != tc.delivered {
			t.Errorf("%s：%s，交没交 %v", tc.name, outcome, delivered)
		}
	}
	for i := range rememberedBatches - 1 {
		send(batch("n", fmt.Sprint(i)))
	}
	if _, delivered := send(batch("e", "body")); delivered {
		t.Error("最近几批里的又交了一遍")
	}
	send(batch("n", "one more"))
	if n := len(f.recent["m1"]); n != rememberedBatches {
		t.Errorf("记着 %d 批", n)
	}
}

func TestReady(t *testing.T) {
	_, f := startCollector(t)
	if !f.Ready(t.Context()) {
		t.Error("开着的说没开")
	}
	closed := httptest.NewServer(nil)
	address := closed.Listener.Addr().String()
	closed.Close()
	gone := NewForwarder(address)
	if gone.Ready(t.Context()) {
		t.Error("没有这个口却说开着")
	}
	if got := gone.Forward(t.Context(), []agentproto.MachineBatch{batch("a", "x")})[0].Outcome; got != agentproto.OutcomeLater {
		t.Errorf("采集器连不上：%s", got)
	}
}
