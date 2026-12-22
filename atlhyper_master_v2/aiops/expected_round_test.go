package aiops

import (
	"fmt"
	"testing"
	"time"
)

// 一次断网带出二十几起：合起来说带出几起、各是什么状态、断了多久；上一周的那次、别的时段、同时在发布的都不算进来
func TestLatestExpectedRound(t *testing.T) {
	start := time.Date(2026, 1, 4, 22, 0, 0, 0, time.UTC)
	until := start.Add(20 * time.Minute)
	window := func(id, ref string, startedAt, until time.Time, change func(*Incident)) *Incident {
		inc := &Incident{ID: id, State: StateRecovery, StartedAt: startedAt, Expected: &IncidentExpected{Kind: ExpectedKindWindow, Label: "每周重启", Ref: ref, Until: until}}
		inc.ActiveSeconds = 120
		if change != nil {
			change(inc)
		}
		return inc
	}
	all := []*Incident{
		{ID: "正常故障", State: StateIncident, StartedAt: start.Add(time.Minute)},
		window("上一周", "7", start.Add(-7*24*time.Hour), until.Add(-7*24*time.Hour), nil),
		window("别的时段", "8", start.Add(time.Minute), until, nil),
		window("同时在发布", "7", start.Add(time.Minute), until, func(i *Incident) { i.Expected.Kind = ExpectedKindRollout }),
		window("还断着", "7", start.Add(2*time.Minute), until, func(i *Incident) { i.State = StateIncident; i.ActiveSeconds = 9999 }),
		window("确认中", "7", start.Add(time.Minute), until, func(i *Incident) { i.State, i.Clearing, i.ActiveSeconds = StateWarning, &IncidentClearing{}, 45 }),
		window("失联", "7", start.Add(time.Minute), until, func(i *Incident) {
			i.State, i.CloseReason, i.EndUnknown, i.ActiveSeconds = StateStable, CloseReasonStale, true, 0
		}),
		window("转成故障", "7", start.Add(time.Minute), until, func(i *Incident) { i.State, i.ActiveSeconds = StateIncident, 9999; i.Expected.OverdueAt = &until }),
	}
	for i := range 17 {
		all = append(all, window(fmt.Sprint("恢复了-", i), "7", start.Add(90*time.Second), until, nil))
	}
	head := all[len(all)-1]
	got := LatestExpectedRound(head, all)
	if got.Total != 21 || got.Ongoing != 1 || got.Clearing != 1 || got.Lost != 1 || got.Overdue != 1 || got.Recovered != 17 {
		t.Errorf("这一次带出几起、各是什么状态：%+v", got)
	}
	if !got.StartedAt.Equal(start.Add(time.Minute)) || got.Expected.Ref != "7" {
		t.Errorf("从最早那一起算起：%+v", got)
	}
	if got.ShortestSeconds == nil || *got.ShortestSeconds != 45 || got.LongestSeconds == nil || *got.LongestSeconds != 120 {
		t.Errorf("断了多久只看已经断完、知道时长的：%v %v", got.ShortestSeconds, got.LongestSeconds)
	}
	if only := LatestExpectedRound(all[4], []*Incident{all[4]}); only.Total != 1 || only.Ongoing != 1 || only.ShortestSeconds != nil || only.LongestSeconds != nil {
		t.Errorf("只有一起、还断着：%+v", only)
	}
	if LatestExpectedRound(nil, all) != nil {
		t.Error("没有计划内的中断时为 nil")
	}
	if got.WithoutNotifySettings().Expected.Label != "" || !got.WithoutNotifySettings().Expected.LabelHidden || got.Expected.Label == "" {
		t.Error("没有通知设置权限的人拿不到时段名；不改原对象")
	}
	if (*ExpectedRound)(nil).WithoutNotifySettings() != nil {
		t.Error("没有时照旧为 nil")
	}
}
