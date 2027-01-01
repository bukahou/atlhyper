package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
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
		providers: []*database.AIProvider{{Name: "Claude", Provider: "anthropic", Roles: []string{"chat"}, Status: database.AIProviderStatusActive}},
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

// 「大模型」一行按各家最近一次调用的结果（调用成功记 active、失败记 error、建好还没调用过是 unknown）：
// 只看分了角色的（没分角色的不会被调用）；有一家最近失败了就提示它，否则有成功的就正常，都还没调用过说还没调用过
func TestBuildAbout_LLMFollowsLastCall(t *testing.T) {
	p := func(name, status string, roles ...string) *database.AIProvider {
		return &database.AIProvider{Name: name, Status: status, Roles: roles}
	}
	for name, c := range map[string]struct {
		providers         []*database.AIProvider
		state, code, prov string
	}{
		"最近一次成功":    {[]*database.AIProvider{p("claude", database.AIProviderStatusActive, "chat", "analysis")}, "ok", "about.llm_ok", "claude"},
		"最近一次失败":    {[]*database.AIProvider{p("claude", database.AIProviderStatusError, "chat")}, "warn", "about.llm_degraded", "claude"},
		"在用的有一家失败":  {[]*database.AIProvider{p("a", database.AIProviderStatusActive, "chat"), p("b", database.AIProviderStatusError, "analysis")}, "warn", "about.llm_degraded", "b"},
		"失败的那家没分角色": {[]*database.AIProvider{p("old", database.AIProviderStatusError), p("claude", database.AIProviderStatusActive, "chat")}, "ok", "about.llm_ok", "claude"},
		"还没调用过":     {[]*database.AIProvider{p("claude", database.AIProviderStatusUnknown, "chat")}, "unknown", "about.llm_untested", "claude"},
		"都没分角色":     {[]*database.AIProvider{p("claude", database.AIProviderStatusActive)}, "unknown", "about.llm_not_configured", ""},
	} {
		got := llmComponent(c.providers, false)
		if string(got.State) != c.state || got.Detail.Code != c.code || (c.prov != "" && got.Detail.Params["provider"] != c.prov) {
			t.Errorf("%s：%+v", name, got)
		}
	}
}
