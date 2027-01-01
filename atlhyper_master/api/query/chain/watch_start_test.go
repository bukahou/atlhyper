package chain

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// 事件开始前 24 小时里才开始看这个集群：第一次启动不是「重启过」，也不说「没有变更」「没有发布」；点名的发布照常
func TestWithRecordingStart(t *testing.T) {
	onset := t0
	window := model.ChainWindow{From: t0.Add(-8 * time.Minute).Format(time.RFC3339), To: t0.Add(25 * time.Minute).Format(time.RFC3339)}
	deploy := []model.ChangeItem{change(changes.KindRollout, "shop", "checkout", t0.Add(-10*time.Minute), "{}")}
	for name, tc := range map[string]struct {
		items           []model.ChangeItem
		master, watched time.Time
		want            []string
	}{
		"刚装好":        {nil, t0.Add(-31 * time.Minute), t0.Add(-30 * time.Minute), []string{phrases.CodeChangesRecordingStarted}},
		"装好之后又重启过":   {nil, t0.Add(-20 * time.Minute), t0.Add(-10 * time.Hour), []string{phrases.CodeChangesRecordingStarted, phrases.CodeChangesRecordingGap}},
		"事件之后主控才重启":  {nil, t0.Add(48 * time.Hour), t0.Add(-10 * time.Hour), []string{phrases.CodeChangesRecordingStarted}},
		"点得出是哪次发布":   {deploy, t0.Add(-31 * time.Minute), t0.Add(-30 * time.Minute), []string{phrases.CodeChangesDeployBeforeOnset}},
		"早就在看、中间重启过": {nil, t0.Add(-2 * time.Hour), time.Time{}, []string{phrases.CodeChangesRecordingGap}},
		"一直在看":       {nil, time.Time{}, time.Time{}, []string{phrases.CodeChangesNoneInWindow, phrases.CodeChangesNoDeploy24h}},
	} {
		t.Run(name, func(t *testing.T) {
			c := &model.IncidentChain{Window: window}
			WithChanges(c, tc.items, &onset, t0, "shop", tc.master, nil, nil)
			WithRecordingStart(c, tc.watched, tc.master)
			if got := codes(c.ChangeSummary); !slices.Equal(got, tc.want) {
				t.Errorf("%v，应为 %v", got, tc.want)
			}
		})
	}
}
