package insight

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// zoneRecorder 记下取事件汇总时用的时区
type zoneRecorder struct {
	*calmStub
	zones *[]string
}

func (z zoneRecorder) GetIncidentsOverview(ctx context.Context, clusterID string, loc *time.Location, now time.Time) (*model.IncidentsOverview, error) {
	*z.zones = append(*z.zones, loc.String())
	return &model.IncidentsOverview{TZ: loc.String()}, nil
}

// 事件页那句的「最近 7 天」与事件页的汇总同一个时区（看的人的）；没给时为 UTC
func TestIncidentsInsight_UsesViewerZone(t *testing.T) {
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	var zones []string
	src := zoneRecorder{calmStub: calm(), zones: &zones}
	if _, err := buildIncidents(context.Background(), src, Request{Scope: phrases.ScopeIncidents, ClusterID: "c1", Loc: tokyo}); err != nil {
		t.Fatal(err)
	}
	if _, err := buildIncidents(context.Background(), src, Request{Scope: phrases.ScopeIncidents, ClusterID: "c1"}); err != nil {
		t.Fatal(err)
	}
	if len(zones) != 2 || zones[0] != "Asia/Tokyo" || zones[1] != "UTC" {
		t.Fatalf("取汇总用的时区：%v", zones)
	}
}

// 总览简报的「最近 7 天」按 now 带的时区（看的人的）切
func TestBrief_UsesViewerZone(t *testing.T) {
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	var zones []string
	if _, err := NewBriefer(zoneRecorder{calmStub: calm(), zones: &zones}).Brief(context.Background(), "c1", briefNow.In(tokyo), false); err != nil {
		t.Fatal(err)
	}
	if len(zones) != 1 || zones[0] != "Asia/Tokyo" {
		t.Fatalf("取汇总用的时区：%v", zones)
	}
}
