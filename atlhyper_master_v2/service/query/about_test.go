package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/agent"
)

func TestBuildAbout(t *testing.T) {
	now := time.Date(2026, 11, 30, 5, 32, 0, 0, time.UTC)
	in := aboutInput{
		now:           now,
		masterVersion: "dev-1a2b3c4",
		masterCommit:  "1a2b3c4d5e6f",
		startedAt:     now.Add(-12 * 24 * time.Hour),
		schemaVersion: 8,
		agents: []agent.AgentInfo{
			{ClusterID: "demo-west", Status: agent.StatusOffline, LastHeartbeat: now.Add(-72 * time.Hour), Version: "dev-0000001"},
			{ClusterID: "demo-east", Status: agent.StatusOnline, LastHeartbeat: now.Add(-12 * time.Second), Version: ""},
		},
		freshness: map[string]*model.FreshnessResponse{
			"demo-east": {CollectorHealthy: true, Signals: []model.SignalFreshnessItem{{Signal: "metrics", Status: model.FreshnessLive}, {Signal: "logs", Status: model.FreshnessStale}}},
		},
		providers: []*database.AIProvider{{Name: "Claude", Provider: "anthropic", Status: "healthy"}},
	}
	got := buildAbout(in)

	if got.Master.Version != "dev-1a2b3c4" || got.Master.StartedAt != "2026-11-18T05:32:00Z" || got.SchemaVersion != 8 {
		t.Errorf("master = %+v, schema = %d", got.Master, got.SchemaVersion)
	}
	// 集群按名字排序；没报版本的显示 unknown
	if len(got.Agents) != 2 || got.Agents[0].ClusterID != "demo-east" || got.Agents[0].Version != "unknown" || got.Agents[1].Status != "offline" {
		t.Errorf("agents = %+v", got.Agents)
	}
	want := map[string]string{
		"master":              "ok",
		"agent:demo-east":     "ok",
		"agent:demo-west":     "down",
		"telemetry:demo-east": "warn", // 有一种信号旧了
		"llm":                 "ok",
	}
	if len(got.Components) != len(want) {
		t.Fatalf("components = %+v", got.Components)
	}
	for _, c := range got.Components {
		if want[c.Key] != c.State {
			t.Errorf("%s = %s, want %s（%+v）", c.Key, c.State, want[c.Key], c)
		}
		if c.Detail.Code == "" {
			t.Errorf("%s 没有说明代码", c.Key)
		}
	}
}

func TestBuildAbout_NothingConfigured(t *testing.T) {
	now := time.Now().UTC()
	got := buildAbout(aboutInput{now: now, startedAt: now, masterVersion: "local"})
	if got.Agents == nil {
		t.Error("没有集群时 agents 应是空数组")
	}
	for _, c := range got.Components {
		if c.Key == "llm" && (c.State != "unknown" || c.Detail.Code != "about.llm_not_configured") {
			t.Errorf("没配模型：%+v", c)
		}
	}
}
