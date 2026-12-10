package insight

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
)

type fakeCapacity struct{ list *model.CapacityForecastList }

func (f fakeCapacity) Forecasts(context.Context, string) (*model.CapacityForecastList, error) {
	return f.list, nil
}

func capacityList(first *model.CapacityForecast) *model.CapacityForecastList {
	l := &model.CapacityForecastList{ComputedAt: "2026-12-01T10:00:00Z", Items: []model.CapacityForecast{
		{Key: "pod_slots", Kind: model.CapacityKindPodSlots, NowPct: 71, Eta: model.CapacityEta{State: model.CapacityEtaNever}},
	}}
	if first != nil {
		l.Items = append([]model.CapacityForecast{*first}, l.Items...)
		days := 0.0
		if first.Eta.Days != nil {
			days = *first.Eta.Days
		}
		l.Summary.First = &model.CapacityFirst{Key: first.Key, Days: days}
	}
	return l
}

func TestBuildCapacity(t *testing.T) {
	ctx := context.Background()
	d := func(v float64) *float64 { return &v }
	vol := &model.CapacityForecast{Key: "volume:data:db", Kind: model.CapacityKindVolume, Subject: model.CapacitySubject{Namespace: "data", Name: "db"},
		NowPct: 77.6, Eta: model.CapacityEta{State: model.CapacityEtaDays, Days: d(17.3)}, Tone: "warn"}

	l := capacityList(vol)
	l.Summary.OverRequested = model.CapacityOverRequested{Bytes: 5 << 30, Services: 3}
	l.Summary.UnderRequested = model.CapacityUnderRequested{Count: 2}
	x, err := buildCapacity(ctx, fakeCapacity{l}, Request{ClusterID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	if x.Tone != model.ToneWarn || x.Headline.Code != CodeCapacityFirstVolume || x.Headline.Params["days"] != 17.0 || x.Headline.Params["pct"] != 78.0 || x.Headline.Params["name"] != "db" {
		t.Errorf("最先用完的存储卷：%+v", x.Headline)
	}
	if len(x.Detail) != 2 || x.Detail[0].Code != CodeCapacityOverRequested || x.Detail[0].Params["memBytes"] != int64(5<<30) || x.Detail[1].Code != CodeCapacityUnderRequested {
		t.Errorf("补充：%+v", x.Detail)
	}

	node := &model.CapacityForecast{Key: "node_memory:n1", Kind: model.CapacityKindNodeMemory, Subject: model.CapacitySubject{Name: "n1"},
		NowPct: 100, Eta: model.CapacityEta{State: model.CapacityEtaAlready}, Tone: "crit"}
	if x, _ := buildCapacity(ctx, fakeCapacity{capacityList(node)}, Request{ClusterID: "c1"}); x.Tone != model.ToneCrit || x.Headline.Code != CodeCapacityFullNode || x.Headline.Params["name"] != "n1" {
		t.Errorf("已经满了：%+v", x)
	}
	if x, _ := buildCapacity(ctx, fakeCapacity{capacityList(nil)}, Request{ClusterID: "c1"}); x.Tone != model.ToneOK || x.Headline.Code != CodeCapacityNothingSoon || len(x.Detail) != 0 {
		t.Errorf("没有会满的：%+v", x)
	}
	if x, _ := buildCapacity(ctx, fakeCapacity{&model.CapacityForecastList{}}, Request{ClusterID: "c1"}); x.Tone != model.ToneUnknown || x.Headline.Code != CodeCapacityNone {
		t.Errorf("还没算过：%+v", x)
	}
	if _, err := buildCapacity(ctx, fakeCapacity{l}, Request{}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("缺集群：%v", err)
	}
}

// 最先用完的是节点的系统盘：句子带节点名与挂载点
func TestBuildCapacity_NodeDisk(t *testing.T) {
	ctx := context.Background()
	d := func(v float64) *float64 { return &v }
	disk := &model.CapacityForecast{Key: "node_disk:node-06", Kind: model.CapacityKindNodeDisk, Subject: model.CapacitySubject{Name: "node-06"}, Mount: "/",
		NowPct: 25.2, FullPct: 90, Eta: model.CapacityEta{State: model.CapacityEtaDays, Days: d(49.5)}}
	x, err := buildCapacity(ctx, fakeCapacity{capacityList(disk)}, Request{ClusterID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	if x.Headline.Code != CodeCapacityFirstDisk || x.Headline.Params["name"] != "node-06" || x.Headline.Params["mount"] != "/" ||
		x.Headline.Params["pct"] != 25.0 || x.Headline.Params["days"] != 50.0 {
		t.Errorf("最先用完的是系统盘：%+v", x.Headline)
	}
	full := &model.CapacityForecast{Key: "node_disk:node-06", Kind: model.CapacityKindNodeDisk, Subject: model.CapacitySubject{Name: "node-06"}, Mount: "/",
		NowPct: 91, FullPct: 90, Eta: model.CapacityEta{State: model.CapacityEtaAlready}, Tone: "crit"}
	if x, _ := buildCapacity(ctx, fakeCapacity{capacityList(full)}, Request{ClusterID: "c1"}); x.Tone != model.ToneCrit || x.Headline.Code != CodeCapacityFullDisk ||
		x.Headline.Params["name"] != "node-06" || x.Headline.Params["mount"] != "/" {
		t.Errorf("系统盘已经满了：%+v", x.Headline)
	}
}
