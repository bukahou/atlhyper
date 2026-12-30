package machineintake

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	trace "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/machine"
)

func traceBatch(t *testing.T, id, machineID string, spans int, service ...string) agentproto.MachineBatch {
	t.Helper()
	list, at := make([]*trace.Span, spans), uint64(time.Now().UnixNano())
	for i := range list {
		one := bytes.Repeat([]byte{byte(i), byte(i >> 8), id[0], 1}, 4)
		list[i] = &trace.Span{TraceId: one, SpanId: one[:8], Name: "GET /pay", StartTimeUnixNano: at, EndTimeUnixNano: at,
			Attributes: []*common.KeyValue{{Key: "note", Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: strings.Repeat("x", 1000)}}}}}
	}
	who := &resource.Resource{}
	for _, name := range service {
		who.Attributes = append(who.Attributes, &common.KeyValue{Key: "service.name", Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: name}}})
	}
	body, err := proto.Marshal(&coltrace.ExportTraceServiceRequest{ResourceSpans: []*trace.ResourceSpans{{Resource: who, ScopeSpans: []*trace.ScopeSpans{{Spans: list}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return agentproto.MachineBatch{ID: id, MachineID: machineID, MachineName: "docker-" + machineID, Signal: agentproto.SignalAppTraces, ContentType: protobufType, Body: body}
}

// 应用的交到它自己的口、整理过；狂打的只丢它自己那台的，别的机器照收，机器自己的指标也照收
func TestForward_Apps(t *testing.T) {
	c, f := startCollector(t)
	f.machines = "127.0.0.1:1" // 应用的不走机器自己的那个口
	send := func(b agentproto.MachineBatch) string {
		return f.Forward(t.Context(), []agentproto.MachineBatch{b})[0].Outcome
	}
	if got := send(traceBatch(t, "a", "m1", 1)); got != agentproto.OutcomeStored || !strings.HasPrefix(c.got[0], "/v1/traces application/x-protobuf ") || !strings.Contains(c.got[0], machine.OutsideNamespace) {
		t.Fatalf("%s，交到了 %.120s", got, c.got)
	}
	bad, metrics := traceBatch(t, "b", "m1", 1), traceBatch(t, "c", "m1", 1)
	bad.Body, metrics.Signal = []byte("x"), agentproto.SignalAppMetrics // 链路送到指标的口：里面没有一个指标
	if got := send(bad); got != agentproto.OutcomeRefused || len(c.got) != 1 {
		t.Errorf("读不懂的：%s，交了 %d 批", got, len(c.got))
	}

	c.answer = http.StatusServiceUnavailable
	many := traceBatch(t, "d", "m1", 6000)
	for range 3 {
		if got := send(many); got != agentproto.OutcomeLater {
			t.Errorf("采集器忙：%s", got)
		}
	}
	if drops := f.MachineAppDrops(); len(drops) != 0 {
		t.Errorf("没有交成的算进了上限：%+v", drops)
	}
	c.answer = 0
	if got := send(many); got != agentproto.OutcomeStored {
		t.Errorf("再送来：%s", got)
	}
	drops := f.MachineAppDrops()
	if len(drops) != 1 || drops[0].Machine != "docker-m1" || drops[0].Kind != machine.AppTraces || drops[0].Items < 800 || drops[0].Items > 1200 {
		t.Errorf("超过上限的：%+v", drops)
	}
	if got := send(traceBatch(t, "e", "m2", 100)); got != agentproto.OutcomeStored || len(f.MachineAppDrops()) != 1 {
		t.Errorf("别的机器的：%s，没收的 %+v", got, f.MachineAppDrops())
	}
	for i := range 8 {
		if got := send(traceBatch(t, string(rune('f'+i)), "m1", 6000)); got == agentproto.OutcomeLater {
			if i < 5 {
				t.Errorf("第 %d 批就让它晚点再送了", i)
			}
			return
		}
	}
	t.Error("一分钟里到得再多也照收")
}

// 服务的名字每次换一个：一台机器上最多认这么多个，多的不收、数得出来；见过的照收，别的机器不受影响
func TestForward_AppsTooManyNames(t *testing.T) {
	_, f := startCollector(t)
	send := func(id int, machineID, service string) {
		t.Helper()
		b := traceBatch(t, "n", machineID, 1, service)
		if got := f.Forward(t.Context(), []agentproto.MachineBatch{b})[0].Outcome; got != agentproto.OutcomeStored {
			t.Fatalf("第 %d 个：%s", id, got)
		}
	}
	for i := range maxServicesPerMachine {
		send(i, "m1", fmt.Sprint("app-", i))
	}
	if drops := f.MachineAppDrops(); len(drops) != 0 {
		t.Fatalf("还没到上限：%+v", drops)
	}
	send(98, "m1", "one-too-many")
	send(99, "m1", "app-3")
	send(100, "m2", "one-too-many")
	if drops := f.MachineAppDrops(); len(drops) != 1 || drops[0].Items != 1 || drops[0].Machine != "docker-m1" {
		t.Errorf("多出来的那一个：%+v", drops)
	}
	if !f.names.admit("m1", "tomorrow", time.Now().Add(serviceNameKept+time.Minute)) {
		t.Error("一天没见的还占着")
	}
}
