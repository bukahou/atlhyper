package machineintake

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	logs "go.opentelemetry.io/proto/otlp/logs/v1"
	"google.golang.org/protobuf/proto"

	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/machine"
)

// collector 假的采集器：按请求体里写的状态码回，记下收到的
type collector struct {
	mu  sync.Mutex
	got []string
	// answer 不为 0 时一律回这个
	answer int
}

func (c *collector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	c.got = append(c.got, fmt.Sprintf("%s %s %s %s|%s|%s %s", r.URL.Path, r.Header.Get("Content-Type"), r.Header.Get("Content-Encoding"),
		r.Header.Get(machine.HeaderHost), r.Header.Get(machine.HeaderName), r.Header.Get(machine.HeaderID), body))
	c.mu.Unlock()
	status := http.StatusOK
	if code, ok := strings.CutPrefix(string(body), "answer "); ok {
		_, _ = fmt.Sscan(code, &status)
	}
	if c.answer != 0 {
		status = c.answer
	}
	w.WriteHeader(status)
}

func startCollector(t *testing.T) (*collector, *Forwarder) {
	t.Helper()
	c := &collector{}
	srv := httptest.NewServer(c)
	t.Cleanup(srv.Close)
	return c, NewForwarder(srv.Listener.Addr().String(), srv.Listener.Addr().String())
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
}

// logBatch 这几条都是 at 那一刻的：上限按数据自己的时刻算在哪一分钟里
func logBatch(t *testing.T, id string, at time.Time, lines int) agentproto.MachineBatch {
	t.Helper()
	req := &collogs.ExportLogsServiceRequest{ResourceLogs: []*logs.ResourceLogs{{ScopeLogs: []*logs.ScopeLogs{{}}}}}
	for i := range lines {
		req.ResourceLogs[0].ScopeLogs[0].LogRecords = append(req.ResourceLogs[0].ScopeLogs[0].LogRecords, &logs.LogRecord{ObservedTimeUnixNano: uint64(at.UnixNano()),
			Body:       &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: fmt.Sprintf("%s %d %s", id, i, strings.Repeat("x", 1000))}},
			Attributes: []*common.KeyValue{{Key: "log.file.path", Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: "/var/log/a.log"}}}}})
	}
	body, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	b := batch(id, string(body))
	b.Signal, b.ContentEncoding = agentproto.SignalLogs, ""
	return b
}

// 日志整理过再交到日志的那一处；读不懂的不交；超过上限的不收、数得出来；没有交成的退回去，再送来不算两遍
func TestForward_Logs(t *testing.T) {
	c, f := startCollector(t)
	now := clockAt
	f.now = func() time.Time { return now }
	send := func(b agentproto.MachineBatch) string {
		return f.Forward(t.Context(), []agentproto.MachineBatch{b})[0].Outcome
	}
	if got := send(logBatch(t, "a", now, 1)); got != agentproto.OutcomeStored || !strings.HasPrefix(c.got[0], "/v1/logs application/x-protobuf  machine/backup-01|backup-01|m1 ") {
		t.Errorf("%s，交到了 %.80s", got, c.got)
	}
	garbage := batch("g", "x")
	garbage.Signal = agentproto.SignalLogs
	other := logBatch(t, "j", now, 1)
	other.ContentType = "application/json"
	for _, b := range []agentproto.MachineBatch{garbage, other} {
		if got := send(b); got != agentproto.OutcomeRefused || len(c.got) != 1 {
			t.Errorf("读不懂的：%s，交了 %d 批", got, len(c.got))
		}
	}
	c.answer = http.StatusServiceUnavailable
	big := logBatch(t, "b", now, 900)
	for range 3 {
		if got := send(big); got != agentproto.OutcomeLater {
			t.Errorf("采集器忙：%s", got)
		}
	}
	if drops := f.MachineLogDrops(); len(drops) != 0 {
		t.Errorf("没有交成的算进了上限：%+v", drops)
	}
	c.answer = 0
	if got := send(big); got != agentproto.OutcomeStored || len(f.MachineLogDrops()) != 0 {
		t.Errorf("再送来：%s，没收的 %+v", got, f.MachineLogDrops())
	}
	send(logBatch(t, "c", now, 901))
	drops := f.MachineLogDrops()
	if len(drops) != 1 || drops[0].Machine != "backup-01" || drops[0].Lines < 700 || drops[0].Lines > 900 {
		t.Fatalf("超过上限的：%+v", drops)
	}
	dropped := drops[0].Lines
	now = now.Add(time.Minute)
	if got := send(logBatch(t, "d", now, 900)); got != agentproto.OutcomeStored || f.MachineLogDrops()[0].Lines != dropped {
		t.Errorf("过了一分钟再送：%s，没收的 %+v", got, f.MachineLogDrops())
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
	gone := NewForwarder(address, address)
	if gone.Ready(t.Context()) {
		t.Error("没有这个口却说开着")
	}
	if got := gone.Forward(t.Context(), []agentproto.MachineBatch{batch("a", "x")})[0].Outcome; got != agentproto.OutcomeLater {
		t.Errorf("采集器连不上：%s", got)
	}
}
