package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 错误详情的堆栈与样例带异常来自哪里；没有调用栈时给日志记录上的源码位置
func TestDetail_ExceptionSource(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-time.Hour), t0
	keyLog := apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", Operation: "POST /pay"}
	keyNoStack := apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", Operation: "GET /cart"}
	agent := &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		withLog := stat(keyLog, 3, from.Add(time.Minute))
		withLog.Samples[0].Source = apm.ErrorSourceLogRecord
		noStack := stat(keyNoStack, 2, from.Add(time.Minute))
		noStack.Samples = []apm.ErrorSample{
			{TraceID: "t1", SpanID: "s1", Timestamp: from, Message: "bad gateway", Source: apm.ErrorSourceStatusMessage},
			{TraceID: "t2", SpanID: "s2", Timestamp: from, Message: "cart missing", Source: apm.ErrorSourceLogRecord, CodeFile: "/app/cart/handler.go", CodeLine: 41},
		}
		return apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 1800, ServiceRequests: map[string]int64{}, Groups: []apm.ErrorGroupStat{withLog, noStack}}
	}}
	s, _ := newTestService(t, agent, t0)
	ctx := context.Background()

	d, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: Fingerprint(keyLog), From: from, To: to, CanReadContent: true})
	if err != nil {
		t.Fatal(err)
	}
	if d.Stack == nil || d.Stack.Source != apm.ErrorSourceLogRecord || d.CodeLocation != nil {
		t.Errorf("堆栈来自日志记录：%+v %+v", d.Stack, d.CodeLocation)
	}
	if len(d.Samples) != 1 || d.Samples[0].ErrorSource != apm.ErrorSourceLogRecord {
		t.Errorf("样例带来源：%+v", d.Samples)
	}

	d, err = s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: Fingerprint(keyNoStack), From: from, To: to, CanReadContent: true})
	if err != nil {
		t.Fatal(err)
	}
	if d.Stack != nil || d.CodeLocation == nil || d.CodeLocation.File != "/app/cart/handler.go" || d.CodeLocation.Line != 41 {
		t.Errorf("没有调用栈时给日志记录上的源码位置：%+v %+v", d.Stack, d.CodeLocation)
	}
	if d.Samples[0].ErrorSource != apm.ErrorSourceStatusMessage {
		t.Errorf("只有状态的样例：%+v", d.Samples[0])
	}
	// 没有 traces.read：不给位置
	if d, _ = s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: Fingerprint(keyNoStack), From: from, To: to}); d.CodeLocation != nil {
		t.Errorf("没有权限不给源码位置：%+v", d.CodeLocation)
	}
}

// 阳性对照：旧版 Agent 不带来源时，堆栈与样例照旧（来源为空串），指纹不变
func TestDetail_OldAgentWithoutSource(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-time.Hour), t0
	agent := &fakeAgent{oldScheme: true, groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 1800, ServiceRequests: map[string]int64{}, Groups: []apm.ErrorGroupStat{stat(keyTimeout, 3, from)}}
	}}
	s, _ := newTestService(t, agent, t0)
	d, err := s.Detail(context.Background(), DetailQuery{ClusterID: "c1", Fingerprint: Fingerprint(keyTimeout), From: from, To: to, CanReadContent: true})
	if err != nil {
		t.Fatal(err)
	}
	if d.Stack == nil || d.Stack.Source != "" || d.Samples[0].ErrorSource != "" || d.Group.Fingerprint != Fingerprint(keyTimeout) {
		t.Errorf("旧版 Agent：%+v %+v", d.Stack, d.Samples)
	}
}
