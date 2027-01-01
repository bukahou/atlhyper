package conformance

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 立刻重查之后体检卡定时重取：读到的要是现查的结果与时刻，不退回上一次自查的——
// Agent 下一份快照还没带上现查的（只带时刻与摘要）、或带上了但整份的时刻仍是上一次自查的，都一样；
// 之后的定时自查（时刻晚于现查）照常换掉。对照：别的服务不受影响
func TestRecheck_LaterSnapshotsDoNotRevert(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	old := apm.ServiceConformance{Namespace: "shop", Name: "gateway", Environment: "dev", ResourceKeys: []string{"service.name"}}
	other := apm.ServiceConformance{Namespace: "shop", Name: "checkout", Environment: "dev", ResourceKeys: []string{"service.name"}}
	fresh := old
	fresh.ResourceKeys = []string{"service.name", "service.namespace"}
	report := func(at time.Time, full bool, services ...apm.ServiceConformance) *apm.ConformanceReport {
		r := &apm.ConformanceReport{CheckedAt: at, WindowMinutes: 15, Digest: apm.ConformanceDigest(services), Full: full}
		if full {
			r.Services = services
		}
		return r
	}
	snapOf := func(r *apm.ConformanceReport) *cluster.ClusterSnapshot {
		return &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Conformance: r}}
	}
	mem := NewReportMemory()
	mem.EnrichSnapshot("cluster-a", snapOf(report(t0, true, other, old)))

	clock := &fixedClock{t: t0.Add(3 * time.Minute)}
	r := NewRechecker(&fakeRunner{result: recheckResult(t, clock.t, fresh)}, clock.now).WithMemory(mem)
	got, err := r.Recheck(context.Background(), "cluster-a", "shop", "gateway", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	keysOf := func(t *testing.T, snap *cluster.ClusterSnapshot, name string) (string, int) {
		t.Helper()
		v := ServiceView(snap.OTel, "shop", name, nil, true, nil)
		if v.Service == nil {
			t.Fatalf("%s 没有结果：%+v", name, v)
		}
		return v.CheckedAt, len(itemByKey(v.Items, "service.namespace").Seen)
	}

	for _, c := range []struct {
		name string
		snap *cluster.ClusterSnapshot
	}{
		{"下一份快照还没带上现查的（只带时刻与摘要）", snapOf(report(t0, false, other, old))},
		{"带上了现查的、整份的时刻仍是上一次自查的", snapOf(report(t0, true, other, fresh))},
	} {
		mem.EnrichSnapshot("cluster-a", c.snap)
		if at, seen := keysOf(t, c.snap, "gateway"); at != got.CheckedAt || seen != 1 {
			t.Errorf("%s：时刻 %s（现查 %s）、service.namespace 收到 %d 个", c.name, at, got.CheckedAt, seen)
		}
		if at, seen := keysOf(t, c.snap, "checkout"); at != "2026-12-01T03:00:00Z" || seen != 0 {
			t.Errorf("%s：别的服务照旧，时刻 %s、%d", c.name, at, seen)
		}
	}

	// 之后的定时自查（晚于现查）：按它的
	later := old
	later.ResourceKeys = []string{"service.name"}
	snap := snapOf(report(t0.Add(10*time.Minute), true, other, later))
	mem.EnrichSnapshot("cluster-a", snap)
	if at, seen := keysOf(t, snap, "gateway"); at != "2026-12-01T03:10:00Z" || seen != 0 {
		t.Errorf("之后的自查换掉现查的：时刻 %s、%d", at, seen)
	}
}

func itemByKey(items []model.ConformanceItem, key string) model.ConformanceItem {
	for _, it := range items {
		if it.Key == key {
			return it
		}
	}
	return model.ConformanceItem{}
}
