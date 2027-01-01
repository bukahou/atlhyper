package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/loggap"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

// 没有装遥测（Agent 说没接存储）：四个信号都是 not_installed，K8s 一项照常。
// 装了但还没有数据、旧版 Agent 没说的，仍是 absent
func TestFreshness_TelemetryNotInstalled(t *testing.T) {
	now := time.Now()
	for telemetry, want := range map[string]model.FreshnessStatus{
		cluster.TelemetryNone:       model.FreshnessNotInstalled,
		cluster.TelemetryClickHouse: model.FreshnessAbsent,
		"":                          model.FreshnessAbsent,
	} {
		resp := freshnessOf(&cluster.ClusterSnapshot{FetchedAt: now, Telemetry: telemetry}, now, loggap.Baseline{})
		for _, s := range resp.Signals {
			expected := want
			if s.Signal == "k8s" {
				expected = model.FreshnessLive
			}
			if s.Status != expected {
				t.Errorf("Agent 报 %q 时 %s = %q，want %q", telemetry, s.Signal, s.Status, expected)
			}
		}
		if resp.Headline.Status != model.FreshnessLive {
			t.Errorf("顶栏以 K8s 为准，实际 %q", resp.Headline.Status)
		}
	}
}

// 关于页：没有装遥测不是采集器停了
func TestBuildAbout_TelemetryNotInstalled(t *testing.T) {
	now := time.Now()
	fresh := freshnessOf(&cluster.ClusterSnapshot{FetchedAt: now, Telemetry: cluster.TelemetryNone}, now, loggap.Baseline{})
	got := buildAbout(aboutInput{now: now, startedAt: now, agents: []agent.AgentInfo{{ClusterID: "c1", Status: agent.StatusOnline}},
		freshness: map[string]*model.FreshnessResponse{"c1": fresh}})
	for _, c := range got.Components {
		if c.Key == "telemetry:c1" {
			if c.State != model.ComponentUnknown || c.Detail.Code != "about.telemetry_not_installed" {
				t.Errorf("没有装遥测：%+v", c)
			}
			return
		}
	}
	t.Error("没有采集这一项")
}
