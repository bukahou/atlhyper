package insight

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// 看了不满 7 天：不说「最近 7 天没有事件」，说从什么时候开始看、到现在没有
func TestQuiet_WatchedLessThanAWeek(t *testing.T) {
	since := briefNow.Add(-26 * time.Hour).UTC().Format(time.RFC3339)
	ov := &model.IncidentsOverview{WatchedSince: &since}
	if got := incidentsInsight(ov); got.Headline.Code != CodeIncidentsQuietSince || got.Headline.Params["at"] != since || got.Tone != model.ToneOK {
		t.Errorf("事件页：%+v", got.Headline)
	}
	b := briefOf(ov, nil, nil, &aiops.ClusterRisk{TotalEntities: 121}, &model.OverviewSignals{}, nil, briefNow)
	if len(b.Body) != 1 || b.Body[0].Code != CodeBriefQuietSince || b.Body[0].Params["at"] != since {
		t.Errorf("首页正文：%+v", b.Body)
	}
	if b.Title.Code != CodeBriefCalm || b.Pill != model.BriefPillAllClear {
		t.Errorf("看了一天多，平时的水平已经学到：标题照旧 %+v %s", b.Title, b.Pill)
	}
}

// 刚开始看（一小时以内）：没有「平时」可比，不说「一切正常，都在平时的范围内」；真有异常、入口没达标时照旧说
func TestBrief_JustInstalled(t *testing.T) {
	since := briefNow.Add(-10 * time.Minute).UTC().Format(time.RFC3339)
	ov := &model.IncidentsOverview{WatchedSince: &since}
	risk := &aiops.ClusterRisk{TotalEntities: 121}
	b := briefOf(ov, nil, nil, risk, &model.OverviewSignals{}, nil, briefNow)
	if b.Title.Code != CodeBriefCalmLearning || b.Title.Params["at"] != since || b.Pill != model.BriefPillLearning || b.Tone != model.ToneOK {
		t.Errorf("刚装好：%+v %s %s", b.Title, b.Pill, b.Tone)
	}
	if b := briefOf(ov, nil, nil, &aiops.ClusterRisk{TotalEntities: 121, AnomalyCount: 2}, &model.OverviewSignals{}, nil, briefNow); b.Title.Code != CodeBriefCalmAnomalies || b.Pill != model.BriefPillWatch {
		t.Errorf("刚装好但有异常信号：%+v %s", b.Title, b.Pill)
	}
	if b := briefOf(ov, nil, nil, risk, &model.OverviewSignals{}, &model.SLOSummary{Judged: 2, Passing: 1}, briefNow); b.Title.Code != CodeBriefCalmIngress || b.Pill != model.BriefPillWatch {
		t.Errorf("刚装好但有入口没达标：%+v %s", b.Title, b.Pill)
	}
}
