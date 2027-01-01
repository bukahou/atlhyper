package insight

import (
	"context"
	"errors"
	"maps"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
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
	if x.Tone != model.ToneWarn || x.Headline.Code != phrases.CodeCapacityFirstVolume || x.Headline.Params["days"] != 17.0 || x.Headline.Params["pct"] != 78.0 || x.Headline.Params["name"] != "db" {
		t.Errorf("最先用完的存储卷：%+v", x.Headline)
	}
	if len(x.Detail) != 2 || x.Detail[0].Code != phrases.CodeCapacityOverRequested || x.Detail[0].Params["memBytes"] != int64(5<<30) || x.Detail[1].Code != phrases.CodeCapacityUnderRequested {
		t.Errorf("补充：%+v", x.Detail)
	}

	node := &model.CapacityForecast{Key: "node_memory:n1", Kind: model.CapacityKindNodeMemory, Subject: model.CapacitySubject{Name: "n1"},
		NowPct: 100, Eta: model.CapacityEta{State: model.CapacityEtaAlready}, Tone: "crit"}
	if x, _ := buildCapacity(ctx, fakeCapacity{capacityList(node)}, Request{ClusterID: "c1"}); x.Tone != model.ToneCrit || x.Headline.Code != phrases.CodeCapacityFullNode || x.Headline.Params["name"] != "n1" {
		t.Errorf("已经满了：%+v", x)
	}
	if x, _ := buildCapacity(ctx, fakeCapacity{capacityList(nil)}, Request{ClusterID: "c1"}); x.Tone != model.ToneOK || x.Headline.Code != phrases.CodeCapacityNothingSoon || len(x.Detail) != 0 {
		t.Errorf("没有会满的：%+v", x)
	}
	if x, _ := buildCapacity(ctx, fakeCapacity{&model.CapacityForecastList{}}, Request{ClusterID: "c1"}); x.Tone != model.ToneUnknown || x.Headline.Code != phrases.CodeCapacityNone {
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
	if x.Headline.Code != phrases.CodeCapacityFirstDisk || x.Headline.Params["name"] != "node-06" || x.Headline.Params["mount"] != "/" ||
		x.Headline.Params["pct"] != 25.0 || x.Headline.Params["days"] != 50.0 {
		t.Errorf("最先用完的是系统盘：%+v", x.Headline)
	}
	full := &model.CapacityForecast{Key: "node_disk:node-06", Kind: model.CapacityKindNodeDisk, Subject: model.CapacitySubject{Name: "node-06"}, Mount: "/",
		NowPct: 91, FullPct: 90, Eta: model.CapacityEta{State: model.CapacityEtaAlready}, Tone: "crit"}
	if x, _ := buildCapacity(ctx, fakeCapacity{capacityList(full)}, Request{ClusterID: "c1"}); x.Tone != model.ToneCrit || x.Headline.Code != phrases.CodeCapacityFullDisk ||
		x.Headline.Params["name"] != "node-06" || x.Headline.Params["mount"] != "/" {
		t.Errorf("系统盘已经满了：%+v", x.Headline)
	}
}

// 各项都还估不出来时不说「没有会用完的」：写数据还不够、最早哪天够；都是刚跳上去的写先不估。估得出一部分的，另写有几项没算进来
func TestBuildCapacity_NotEnoughData(t *testing.T) {
	item := func(state string, days int) model.CapacityForecast {
		return model.CapacityForecast{Kind: model.CapacityKindVolume, Days: days, Eta: model.CapacityEta{State: state}}
	}
	const short, jumped, never = model.CapacityEtaInsufficient, model.CapacityEtaAfterJump, model.CapacityEtaNever
	for name, c := range map[string]struct {
		items  []model.CapacityForecast
		tone   model.Tone
		code   string
		params map[string]any
		detail string
	}{
		"都不够":         {[]model.CapacityForecast{item(short, 2), item(short, 5), item(short, 1)}, model.ToneUnknown, "capacity.not_enough_data", map[string]any{"days": 5, "minDays": 7, "left": 2}, ""},
		"不够的与刚跳上去的":   {[]model.CapacityForecast{item(short, 3), item(jumped, 20)}, model.ToneUnknown, "capacity.not_enough_data", map[string]any{"days": 3, "minDays": 7, "left": 4}, ""},
		"都是刚跳上去的":     {[]model.CapacityForecast{item(jumped, 20), item(jumped, 9)}, model.ToneUnknown, "capacity.just_jumped", map[string]any{}, ""},
		"有的估得出、有的估不出": {[]model.CapacityForecast{item(never, 20), item(short, 3), item(jumped, 9)}, model.ToneOK, phrases.CodeCapacityNothingSoon, map[string]any{}, "capacity.not_counted"},
		"都估得出":        {[]model.CapacityForecast{item(never, 20)}, model.ToneOK, phrases.CodeCapacityNothingSoon, map[string]any{}, ""},
	} {
		x, err := buildCapacity(context.Background(), fakeCapacity{&model.CapacityForecastList{ComputedAt: "2026-12-28T00:00:00Z", Items: c.items, Params: model.CapacityParams{MinDays: 7}}}, Request{ClusterID: "c1"})
		if err != nil {
			t.Fatal(err)
		}
		if x.Tone != c.tone || x.Headline.Code != c.code || !maps.Equal(x.Headline.Params, c.params) {
			t.Errorf("%s：%s %+v，应为 %s %s %v", name, x.Tone, x.Headline, c.tone, c.code, c.params)
		}
		if got := len(x.Detail) == 1; got != (c.detail != "") || got && (x.Detail[0].Code != c.detail || x.Detail[0].Params["count"] != 2) {
			t.Errorf("%s 的补充：%+v", name, x.Detail)
		}
	}
}
