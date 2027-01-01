package capacity

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

// 卷的用量沿用着上一份：刚沿用的还当现在的，太久没查到的不当成现在的
func TestLiveOf_VolumeReused(t *testing.T) {
	item := model.CapacityForecast{Kind: model.CapacityKindVolume, Subject: model.CapacitySubject{Namespace: "data", Name: "db-data"}}
	now := time.Now()
	for _, c := range []struct {
		name  string
		stale []cluster.StaleKind
		live  bool
	}{
		{"查到了", nil, true},
		{"沿用一分钟", []cluster.StaleKind{{Kind: cluster.OTelSignalVolumes, LastSuccessAt: now.Add(-time.Minute)}}, true},
		{"沿用半小时", []cluster.StaleKind{{Kind: cluster.OTelSignalVolumes, LastSuccessAt: now.Add(-30 * time.Minute)}}, false},
	} {
		snap := &cluster.ClusterSnapshot{FetchedAt: now, OTel: &cluster.OTelSnapshot{StaleSignals: c.stale,
			VolumesNow: []metrics.VolumeUsageNow{{Namespace: "data", PVC: "db-data", UsedBytes: 5, CapacityBytes: 10}}}}
		if live := liveOf(snap, item); (live != nil) != c.live {
			t.Errorf("%s：%+v，要有现在的用量 = %v", c.name, live, c.live)
		}
	}
}
