package aiops

import (
	"testing"
	"time"
)

func kindsOf(list []IncidentMoment) string {
	out := ""
	for i, m := range list {
		if i > 0 {
			out += " "
		}
		out += m.Kind
	}
	return out
}

func TestMomentsOf(t *testing.T) {
	at := func(min int) time.Time {
		return time.Date(2026, 12, 20, 6, 0, 0, 0, time.UTC).Add(time.Duration(min) * time.Minute)
	}
	ptr := func(t time.Time) *time.Time { return &t }
	base := func(edit func(*IncidentDetail)) *IncidentDetail {
		d := &IncidentDetail{Incident: Incident{StartedAt: at(1), State: StateIncident}}
		d.LastActiveAt = at(1)
		edit(d)
		return d
	}
	for _, c := range []struct {
		name string
		d    *IncidentDetail
		want string
	}{
		{"进行中只有开始", base(func(*IncidentDetail) {}), "started"},
		{"计划内的发布：开始发布、断开、恢复、关闭", base(func(d *IncidentDetail) {
			d.State, d.Expected, d.ExpectedRelease = StateStable, &IncidentExpected{Kind: ExpectedKindRollout}, &IncidentRelease{At: at(0)}
			d.ActualRecovery, d.ResolvedAt = &IncidentActualRecovery{At: ptr(at(2)), RiskFellAt: ptr(at(3))}, ptr(at(12))
		}), "release started recovered closed"},
		{"没在预定时间恢复：列出转成正常故障的时刻", base(func(d *IncidentDetail) {
			d.Expected = &IncidentExpected{Kind: ExpectedKindWindow, OverdueAt: ptr(at(30))}
		}), "started overdue"},
		{"恢复之后又出问题", base(func(d *IncidentDetail) { d.LastActiveAt = at(40) }), "started reopened"},
		{"拿不到服务恢复的时刻用风险回落", base(func(d *IncidentDetail) {
			d.State, d.ActualRecovery = StateRecovery, &IncidentActualRecovery{UnknownReason: RecoveryUnknownNoReadyState, RiskFellAt: ptr(at(20))}
		}), "started recovered"},
		{"还在确认回落：不说恢复", base(func(d *IncidentDetail) {
			d.Clearing, d.ActualRecovery = &IncidentClearing{Since: at(20)}, &IncidentActualRecovery{RiskFellAt: ptr(at(20))}
		}), "started"},
		{"失联关闭：不知道何时恢复，只列关闭", base(func(d *IncidentDetail) {
			d.State, d.ActualRecovery, d.ResolvedAt = StateStable, &IncidentActualRecovery{UnknownReason: RecoveryUnknownLost}, ptr(at(90))
		}), "started closed"},
		{"探测看到恢复早于事件开始（主控看到探测有延迟）：用风险回落", base(func(d *IncidentDetail) {
			d.State, d.ActualRecovery = StateRecovery, &IncidentActualRecovery{At: ptr(at(0)), Basis: ActualRecoveryProbeOK, RiskFellAt: ptr(at(4))}
		}), "started recovered"},
	} {
		if got := kindsOf(MomentsOf(c.d)); got != c.want {
			t.Errorf("%s：%s，要 %s", c.name, got, c.want)
		}
	}
}
