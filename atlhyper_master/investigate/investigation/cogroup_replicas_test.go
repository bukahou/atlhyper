package investigation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

func crashIncident(id, pod, group string, at time.Time) *database.AIOpsIncident {
	return &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "incident", Severity: "medium", Source: database.IncidentSourceDetected,
		Subject: "shop/pod/" + pod, RootCause: "shop/pod/" + pod, CoGroupID: group, StartedAt: at, CreatedAt: at}
}

// 副本组的上下文：写成「同一组副本先后出同样的事」，列出各起与开立时刻、相隔多久，让代表找共同的原因（不写成同一时刻同一条检测）
func TestDescribeCoGroup_Replicas(t *testing.T) {
	at := time.Date(2026, 12, 8, 2, 13, 41, 0, time.UTC)
	rows := []*database.AIOpsIncident{
		crashIncident("inc-1", "cache-0", "inc-1", at), crashIncident("inc-2", "cache-1", "inc-1", at.Add(8*time.Minute)),
		crashIncident("inc-3", "cache-2", "inc-1", at.Add(10*time.Minute)),
	}
	got := describeCoGroup(rows[0], rows, "")
	for _, want := range []string{"同一组副本先后出同样的事", "3 起", "Pod shop/cache-0", "Pod shop/cache-2", "10 分钟之内", "这一起是代表", "共同的原因"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺「%s」：\n%s", want, got)
		}
	}
	for _, bad := range []string{"同一时刻", "检测目标"} {
		if strings.Contains(got, bad) {
			t.Errorf("副本组不写「%s」：\n%s", bad, got)
		}
	}
}

// 组员不自动调查时，时间线那一条带上组的种类（页面按种类写成话）
func TestSkipGrouped_CarriesKind(t *testing.T) {
	db := openResumeDB(t)
	at := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	for _, inc := range []*database.AIOpsIncident{crashIncident("inc-1", "cache-0", "", at), crashIncident("inc-2", "cache-1", "", at.Add(time.Second))} {
		if err := db.AIOpsIncident.CreateIncident(t.Context(), inc); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AIOpsIncident.SetCoGroup(t.Context(), "inc-1", []string{"inc-1", "inc-2"}); err != nil {
		t.Fatal(err)
	}
	e := NewEnricher(db.AIOpsIncident, db.AIReport, newMockAIService("{}"))
	e.skipGrouped(context.Background(), "inc-2", "inc-1")
	timeline, err := db.AIOpsIncident.GetTimeline(t.Context(), "inc-2")
	if err != nil {
		t.Fatal(err)
	}
	var skip *aiops.InvestigationSkip
	for _, row := range timeline {
		if row.EventType == aiops.TimelineInvestigationSkipped {
			skip = &aiops.InvestigationSkip{}
			if err := json.Unmarshal([]byte(row.Detail), skip); err != nil {
				t.Fatal(err)
			}
		}
	}
	if skip == nil || skip.Reason != aiops.InvestigationSkipGrouped || skip.GroupKind != model.CoGroupKindReplicas || skip.GroupSize != 2 {
		t.Fatalf("时间线的 grouped：%+v", skip)
	}
	if text := groupedSkipText(skip); !strings.Contains(text, "同一组副本先后出同样的事") {
		t.Errorf("给模型的时间线写法：%s", text)
	}
}
