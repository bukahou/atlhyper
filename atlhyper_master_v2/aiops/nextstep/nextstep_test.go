package nextstep

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

var began = time.Date(2026, 12, 25, 1, 55, 0, 0, time.UTC)

func incident(source string, state aiops.EntityState, change func(*aiops.Incident)) *aiops.Incident {
	inc := &aiops.Incident{ID: "inc-1", Source: source, State: state, StartedAt: began}
	if state == aiops.StateIncident {
		at := began.Add(5 * time.Minute)
		inc.EscalatedAt = &at
	}
	if change != nil {
		change(inc)
	}
	return inc
}

// 每一步说得出现在在哪、还要好多久、多久自动关闭；数都来自推进事件的那几处
func TestDescribe_ByStep(t *testing.T) {
	since, closeAt := began.Add(time.Hour), began.Add(49*time.Hour)
	cases := []struct {
		name string
		inc  *aiops.Incident
		obs  *aiops.IncidentObservation
		has  []string
		not  []string
	}{
		{"事件中、没回落", incident(database.IncidentSourceDetected, aiops.StateIncident, nil), nil,
			[]string{"还在进行中", "15 以下并保持 10 分钟", "最近 15 分钟合计", "观察 48 小时", "不到 1 小时 又出问题"}, []string{"已经恢复"}},
		{"警告、没升级过", incident(database.IncidentSourceDetected, aiops.StateWarning, nil), nil,
			[]string{"保持 5 分钟", "观察 6 小时", "关闭之前都算这一起"}, []string{"另开一起"}},
		{"已回落在确认", incident(database.IncidentSourceDetected, aiops.StateIncident, func(i *aiops.Incident) {
			i.Clearing = aiops.NewIncidentClearing(began.Add(20*time.Minute), began.Add(30*time.Minute), began.Add(21*time.Minute))
		}), nil, []string{"已经回落（从 2026-12-25T02:15:00+00:00 起）", "到 2026-12-25T02:25:00+00:00 没有回升就算恢复"}, []string{"没有回落"}},
		{"恢复观察中", incident(database.IncidentSourceDetected, aiops.StateRecovery, func(i *aiops.Incident) { i.EscalatedAt = &began }),
			&aiops.IncidentObservation{Since: &since, CloseAt: &closeAt},
			[]string{"已经恢复", "到 2026-12-27T02:55:00+00:00 没有再出问题就自动关闭"}, []string{"怎样算恢复"}},
		{"从外面打不开", incident(database.IncidentSourceDetector, aiops.StateIncident, func(i *aiops.Incident) {
			i.Detector = &aiops.IncidentDetector{Key: string(model.DetectorProbeUnreachable), Target: "shop.example.com"}
		}), nil, []string{"10 分钟里每一次探测都打得开", "时好时坏时会一直进行中", "48 小时"}, []string{"风险分"}},
		{"告警条件", incident(database.IncidentSourceCondition, aiops.StateIncident, nil), nil, []string{"回到线内并保持 5 分钟"}, []string{"风险分"}},
		{"计划内的中断", incident(database.IncidentSourceDetected, aiops.StateWarning, func(i *aiops.Incident) {
			i.Expected = &aiops.IncidentExpected{Kind: aiops.ExpectedKindWindow, Until: closeAt}
		}), nil, []string{"确认恢复就关闭", "还没恢复就转成正常故障"}, []string{"观察 6 小时"}},
		{"数据断了", incident(database.IncidentSourceDetected, aiops.StateWarning, func(i *aiops.Incident) { i.EvidenceGaps = []aiops.EvidenceGap{{}} }), nil,
			[]string{"数据回来之前不判断回落与恢复"}, nil},
	}
	for _, c := range cases {
		got := Describe(c.inc, c.obs, time.UTC)
		for _, s := range c.has {
			if !strings.Contains(got, s) {
				t.Errorf("%s：没有写「%s」：\n%s", c.name, s, got)
			}
		}
		for _, s := range c.not {
			if strings.Contains(got, s) {
				t.Errorf("%s：不该写「%s」：\n%s", c.name, s, got)
			}
		}
	}
	closed := incident(database.IncidentSourceDetected, aiops.StateStable, func(i *aiops.Incident) { i.ResolvedAt = &closeAt })
	if got := Describe(closed, nil, time.UTC); got != "" {
		t.Errorf("已关闭的不写：%s", got)
	}
}
