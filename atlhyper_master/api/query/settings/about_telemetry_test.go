package settings

import (
	"testing"
	"time"

	infraquery "AtlHyper/atlhyper_master/api/query/infra"
	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/agent"
	"AtlHyper/model/cluster"
)

// 关于页：没有装遥测不是采集器停了
func TestBuildAbout_TelemetryNotInstalled(t *testing.T) {
	now := time.Now()
	fresh, err := infraquery.NewOTelQuery(&querytest.MockStore{Snap: &cluster.ClusterSnapshot{FetchedAt: now, Telemetry: cluster.TelemetryNone}}, nil).GetSignalFreshness(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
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
