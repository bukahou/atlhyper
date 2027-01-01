package infra

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/loggap"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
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
