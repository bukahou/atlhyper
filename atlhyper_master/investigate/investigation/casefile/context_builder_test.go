package casefile

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/store/database"
)

// TestBuildIncidentContext 上下文构建正确性
func TestBuildIncidentContext(t *testing.T) {
	incident := casefiletest.MakeTestIncident()
	entities := casefiletest.MakeTestEntities()
	timeline := casefiletest.MakeTestTimeline()
	historical := []*database.AIOpsIncident{
		{ID: "inc-old-001", RootCause: "node/worker-3", StartedAt: time.Now().Add(-7 * 24 * time.Hour), DurationS: 2700},
	}

	ctx := contextOf(incident, entities, timeline, historical)

	if ctx.IncidentSummary == "" {
		t.Fatal("expected non-empty IncidentSummary")
	}
	if ctx.RootCauseEntity == "" {
		t.Fatal("expected non-empty RootCauseEntity")
	}
	if ctx.AffectedEntities == "" {
		t.Fatal("expected non-empty AffectedEntities")
	}
	if ctx.TimelineText == "" {
		t.Fatal("expected non-empty TimelineText")
	}
	if ctx.HistoricalContext == "" {
		t.Fatal("expected non-empty HistoricalContext")
	}
}

// TestBuildIncidentContext_NoRootCause 无根因实体
func TestBuildIncidentContext_NoRootCause(t *testing.T) {
	incident := casefiletest.MakeTestIncident()
	entities := []*database.AIOpsIncidentEntity{
		{IncidentID: "inc-test-001", EntityKey: "default/pod/api-abc", Role: "affected"},
	}

	ctx := contextOf(incident, entities, nil, nil)
	if ctx.RootCauseEntity != "根因实体: 未识别" {
		t.Fatalf("expected '根因实体: 未识别', got '%s'", ctx.RootCauseEntity)
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		seconds  int64
		expected string
	}{
		{0, "进行中"},
		{30, "30 秒"},
		{120, "2 分钟"},
		{3600, "1.0 小时"},
		{7200, "2.0 小时"},
	}

	for _, tt := range tests {
		result := formatDuration(tt.seconds)
		if result != tt.expected {
			t.Errorf("formatDuration(%d) = '%s', expected '%s'", tt.seconds, result, tt.expected)
		}
	}
}

// TestBuildTimeline_Truncation 时间线超过上限时截断
func TestBuildTimeline_Truncation(t *testing.T) {
	now := time.Now()
	timeline := make([]*database.AIOpsIncidentTimeline, 50)
	for i := range timeline {
		timeline[i] = &database.AIOpsIncidentTimeline{
			ID:        int64(i + 1),
			Timestamp: now.Add(-time.Duration(50-i) * time.Minute),
			EventType: "test",
			EntityKey: fmt.Sprintf("entity-%d", i),
			Detail:    "detail",
		}
	}

	result := buildTimeline(timeline, len(timeline))

	// 应包含省略提示
	if !strings.Contains(result, "省略前") {
		t.Fatal("expected truncation notice for timeline")
	}
	// 应包含最后一条（最新的）
	if !strings.Contains(result, "entity-49") {
		t.Fatal("expected latest entry to be preserved")
	}
}

// TestBuildHistorical_Truncation 历史事件超过上限时截断
func TestBuildHistorical_Truncation(t *testing.T) {
	now := time.Now()
	incidents := make([]*database.AIOpsIncident, 20)
	for i := range incidents {
		incidents[i] = &database.AIOpsIncident{
			ID:        fmt.Sprintf("inc-%03d", i),
			RootCause: "node/worker-1",
			StartedAt: now.Add(-time.Duration(i+1) * 24 * time.Hour),
			DurationS: 3600,
		}
	}

	result := buildHistorical(incidents, len(incidents))

	// 应包含省略提示
	if !strings.Contains(result, "省略") {
		t.Fatal("expected truncation notice for historical")
	}
	// 总数应显示 20
	if !strings.Contains(result, "20 个") {
		t.Fatal("expected total count 20 in header")
	}
}

// TestBuildEntities_Truncation 实体数超过上限时截断
func TestBuildEntities_Truncation(t *testing.T) {
	entities := make([]*database.AIOpsIncidentEntity, 60)
	for i := range entities {
		entities[i] = &database.AIOpsIncidentEntity{
			EntityKey:  fmt.Sprintf("entity-%d", i),
			EntityType: "pod",
			RFinal:     0.5,
			Role:       "affected",
		}
	}

	result := buildEntities(entities, len(entities))

	// 应包含省略提示
	if !strings.Contains(result, "省略") {
		t.Fatal("expected truncation notice for entities")
	}
	// 总数应显示 60
	if !strings.Contains(result, "60 个") {
		t.Fatal("expected total count 60 in header")
	}
}
