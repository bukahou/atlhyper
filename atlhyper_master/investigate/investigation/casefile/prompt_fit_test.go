package casefile

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

func longTimeline(start time.Time, n, detail int) []*database.AIOpsIncidentTimeline {
	out := make([]*database.AIOpsIncidentTimeline, n)
	for i := range out {
		out[i] = &database.AIOpsIncidentTimeline{Timestamp: start.Add(time.Duration(i) * time.Minute), EventType: aiops.TimelineAnomalyDetected, EntityKey: "shop/pod/checkout-1",
			Detail: fmt.Sprintf("第 %03d 条 %s", i, strings.Repeat("长", detail))}
	}
	return out
}

func longPlans(n int) *model.PlanListing {
	three := int32(3)
	out := &model.PlanListing{}
	for i := range n {
		out.Plans = append(out.Plans, &model.ActionPlan{Title: fmt.Sprintf("方案 %02d %s", i, strings.Repeat("很长的标题", 30)), Status: model.PlanKept,
			Change: model.PlanChange{Kind: model.ChangeScale, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "checkout"}, Replicas: &three}})
	}
	return out
}

// 材料太长时先留最近的进展：最新的几条时间线一定在、被省掉的是旧的；整节没列的写明共几条、不写成「无」；缩完总在上限以内
func TestPrompt_KeepsNewestAndFitsLimit(t *testing.T) {
	start := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	for name, ev := range map[string]*IncidentEvidence{
		"时间线很长":   {Timeline: longTimeline(start, 60, 150)},
		"方案很长":    {Timeline: longTimeline(start, 12, 20), plans: planEvidence{listing: longPlans(40)}},
		"两样都很长":   {Timeline: longTimeline(start, 60, 150), plans: planEvidence{listing: longPlans(40)}},
		"单行就超过上限": {Timeline: longTimeline(start, 3, 9000), plans: planEvidence{listing: longPlans(40)}},
	} {
		t.Run(name, func(t *testing.T) {
			ev.Incident = &database.AIOpsIncident{ID: "inc-1", State: "incident", Severity: "high", StartedAt: start}
			for i := range 40 {
				ev.Entities = append(ev.Entities, &database.AIOpsIncidentEntity{EntityKey: fmt.Sprintf("shop/pod/checkout-%d", i), RFinal: 0.5})
				ev.Historical = append(ev.Historical, &database.AIOpsIncident{ID: fmt.Sprintf("inc-old-%d", i), StartedAt: start, RootCause: "shop/pod/checkout-1"})
			}
			p := (&Sources{}).BuildPromptWithTruncation(ev)
			if n := len(p.System) + len(p.User); n > MaxPromptChars {
				t.Errorf("缩完仍超上限：%d > %d", n, MaxPromptChars)
			}
			last := len(ev.Timeline) - 1
			if !strings.Contains(p.User, fmt.Sprintf("第 %03d 条", last)) {
				t.Errorf("最近的一条要留着：\n%s", p.User)
			}
			if strings.Contains(p.User, "第 000 条") && last > MaxTimelineEntries {
				t.Error("留下的是旧的")
			}
			for _, lie := range []string{"历史相似事件: 无", "受影响实体: 无", "时间线: 无记录"} {
				if strings.Contains(p.User, lie) {
					t.Errorf("省略了不能写成 %q", lie)
				}
			}
		})
	}
}

// 没读到的几样各写没读到，不写成没有
func TestContext_ReadFailuresAreStated(t *testing.T) {
	ev := &IncidentEvidence{Incident: &database.AIOpsIncident{ID: "inc-1", CoGroupID: "inc-0", State: "incident", StartedAt: time.Now()},
		eventsQueried: true, recordedFailed: true, concurrentFailed: true, coGroupFailed: true, snapshotFailed: true, historyFailed: true, plans: planEvidence{failed: true}}
	pc := ev.PromptContext(0)
	for name, text := range map[string]string{"K8s 事件": pc.K8sEvents, "同时段": pc.ConcurrentIncidents, "同一组": pc.CoGroup, "快照": pc.PodStates, "历史": pc.HistoricalContext, "方案": pc.Plans} {
		if !strings.Contains(text, "没读到") {
			t.Errorf("%s：没读到要写明：%q", name, text)
		}
	}
	if strings.Contains(pc.ConcurrentIncidents, "无其他事件") {
		t.Errorf("没读到不写成没有：%q", pc.ConcurrentIncidents)
	}
}

// failingReads 同时段与记下的 K8s 事件读不到
type failingReads struct {
	database.AIOpsIncidentRepository
}

func (failingReads) List(context.Context, database.AIOpsIncidentQueryOpts) ([]*database.AIOpsIncident, error) {
	return nil, errors.New("库忙")
}

func TestAssemble_ConcurrentReadFailure(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-1")
	e := &Sources{IncidentRepo: failingReads{db.AIOpsIncident}, ReportRepo: db.AIReport}
	ev, err := e.AssembleIncidentContext(context.Background(), "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := ev.PromptContext(0).ConcurrentIncidents; !strings.Contains(got, "没读到") {
		t.Errorf("同时段没读到要写明：%q", got)
	}
}

// TestPromptTruncation_NormalPrompt 正常长度不截断
func TestPromptTruncation_NormalPrompt(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
	entities := casefiletest.MakeTestEntities()
	timeline := casefiletest.MakeTestTimeline()

	e := &Sources{}
	prompt := e.BuildPromptWithTruncation(&IncidentEvidence{Incident: inc, Entities: entities, Timeline: timeline})

	totalChars := len(prompt.System) + len(prompt.User)
	if totalChars > MaxPromptChars {
		t.Fatalf("normal prompt should be under limit, got %d", totalChars)
	}
	// 确认包含关键内容
	if !strings.Contains(prompt.User, "node/worker-3") {
		t.Fatal("prompt should contain root cause entity")
	}
}

// TestPromptTruncation_LargePrompt 超长 Prompt 被截断
func TestPromptTruncation_LargePrompt(t *testing.T) {
	inc := casefiletest.MakeTestIncident()

	// 构造大量实体
	entities := make([]*database.AIOpsIncidentEntity, 200)
	for i := range entities {
		entities[i] = &database.AIOpsIncidentEntity{
			IncidentID: "inc-test-001",
			EntityKey:  fmt.Sprintf("default/pod/very-long-name-pod-%d-with-extra-padding-text", i),
			EntityType: "pod",
			RLocal:     0.5,
			RFinal:     0.6,
			Role:       "affected",
		}
	}

	// 构造大量时间线
	now := time.Now()
	timeline := make([]*database.AIOpsIncidentTimeline, 100)
	for i := range timeline {
		timeline[i] = &database.AIOpsIncidentTimeline{
			ID:         int64(i + 1),
			IncidentID: "inc-test-001",
			Timestamp:  now.Add(-time.Duration(100-i) * time.Minute),
			EventType:  "metric_anomaly",
			EntityKey:  fmt.Sprintf("default/pod/pod-%d", i),
			Detail:     strings.Repeat("这是一段很长的详情描述文本用于填充", 5),
		}
	}

	// 构造大量历史事件
	historical := make([]*database.AIOpsIncident, 50)
	for i := range historical {
		historical[i] = &database.AIOpsIncident{
			ID:        fmt.Sprintf("inc-hist-%03d", i),
			RootCause: fmt.Sprintf("node/worker-%d", i),
			StartedAt: now.Add(-time.Duration(i+1) * 24 * time.Hour),
			DurationS: int64(3600 + i*100),
		}
	}

	e := &Sources{}
	prompt := e.BuildPromptWithTruncation(&IncidentEvidence{Incident: inc, Entities: entities, Timeline: timeline, Historical: historical})

	totalChars := len(prompt.System) + len(prompt.User)
	if totalChars > MaxPromptChars {
		t.Fatalf("truncated prompt should be under limit, got %d (max %d)", totalChars, MaxPromptChars)
	}
}
