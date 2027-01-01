package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 时间窗按请求的起止写整：Agent 把起点对齐到桶（从 30 秒处起的一小时，结果从整分起），这时起止相差 60.5 分钟，
// 页面上照起止算会写成「1 小时 1 分钟」；随列表给的 window 是请求的那一段
func TestList_WindowIsRequestedSpan(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	to := t0.Add(30 * time.Second)
	from := to.Add(-time.Hour)
	agent := &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{From: from.Truncate(time.Minute), To: to, StepSeconds: 60}
	}}
	s, _ := newTestService(t, agent, t0)
	l, err := s.List(context.Background(), ListQuery{ClusterID: "c1", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if l.Window.Minutes != 60 || !l.Window.From.Equal(from) || !l.Window.To.Equal(to) {
		t.Errorf("window 是请求的一小时：%+v", l.Window)
	}
}
