package changes

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// storedRepo 查得到已写进去的变更（主控重启后从库里认出哪些断开已经记过）
type storedRepo struct {
	fakeRepo
	readFail error
	reads    int
}

func (f *storedRepo) List(_ context.Context, q database.ChangeEventQuery) ([]database.ChangeEvent, error) {
	if slices.Contains(q.Kinds, KindNodeNICDown) {
		f.reads++
	}
	if f.readFail != nil {
		return nil, f.readFail
	}
	var out []database.ChangeEvent
	for _, e := range f.events {
		if e.ClusterID == q.ClusterID && slices.Contains(q.Kinds, e.Kind) && !e.At.Before(q.Since) {
			e.At = e.At.Truncate(time.Second) // 库里只到秒
			out = append(out, e)
		}
	}
	return out, nil
}

// nicDrop 起点之后第 sec 秒看到的一次断开（前一次采样在 15 秒前）
func nicDrop(sec, times int) metrics.CarrierDrop {
	at := t0.Add(time.Duration(sec) * time.Second)
	return metrics.CarrierDrop{At: at, After: at.Add(-15 * time.Second), Times: times}
}

func nicSnap(at time.Time, nic string, drops ...metrics.CarrierDrop) *cluster.ClusterSnapshot {
	c := &metrics.NetworkCarrier{WindowSeconds: 86400, From: at.Add(-24 * time.Hour), Recent: drops}
	return &cluster.ClusterSnapshot{FetchedAt: at, OTel: &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{
		{NodeName: "n1", Networks: []metrics.NodeNetwork{{Interface: nic, Up: true, Carrier: c}, {Interface: "wlan0"}}}}}}
}

func nicEvents(repo *storedRepo) []string {
	var out []string
	for _, e := range repo.events {
		out = append(out, e.At.Sub(t0).String()+" "+e.EntityKey+" "+e.Detail)
	}
	return out
}

func TestNICDrops_RecordedOnce(t *testing.T) {
	src, repo := &fakeSource{}, &storedRepo{}
	r := NewChangeRecorder(src, repo)
	drops := []metrics.CarrierDrop{nicDrop(60, 1)}
	src.snap = nicSnap(t0.Add(90*time.Second), "eno1", drops...)
	r.OnSnapshot("c1")
	r.OnSnapshot("c1")
	want := []string{`1m0s _cluster/node/n1 {"nic":"eno1","times":1}`}
	if got := nicEvents(repo); !slices.Equal(got, want) {
		t.Fatalf("断一次记一条，同一次不重复：%q", got)
	}
	if e := repo.events[0]; e.Kind != KindNodeNICDown || e.Origin != OriginNone || e.Source != SourceK8s {
		t.Errorf("种类、来源：%+v", e)
	}

	// 主控重启：库里已有这一次，不再记
	again := NewChangeRecorder(src, repo)
	again.OnSnapshot("c1")
	again.OnSnapshot("c1")
	if len(repo.events) != 1 || repo.reads != 2 {
		t.Errorf("重启后按库里的认，读一次就够：%q，读了 %d 次", nicEvents(repo), repo.reads)
	}
}

// 反复断开：第一次马上记，之后的攒满 10 分钟合成一条，次数不丢
func TestNICDrops_FlappingIsMerged(t *testing.T) {
	src, repo := &fakeSource{}, &storedRepo{}
	r := NewChangeRecorder(src, repo)
	var drops []metrics.CarrierDrop
	for sec := 0; sec <= 25*60; sec += 30 {
		drops = append(drops, nicDrop(sec, 1))
		src.snap = nicSnap(t0.Add(time.Duration(sec)*time.Second), "eno1", drops...)
		r.OnSnapshot("c1")
	}
	want := []string{
		`0s _cluster/node/n1 {"nic":"eno1","times":1}`,
		`30s _cluster/node/n1 {"nic":"eno1","spanSeconds":600,"times":21}`,
		`11m0s _cluster/node/n1 {"nic":"eno1","spanSeconds":600,"times":21}`,
	}
	if got := nicEvents(repo); !slices.Equal(got, want) {
		t.Errorf("得到 %q", got)
	}
}

// 第一次见到时补记最近 24 小时里的，隔得远的各记一条；写库失败下一份再试；读库失败这一轮不记
func TestNICDrops_BackfillAndRetry(t *testing.T) {
	src, repo := &fakeSource{}, &storedRepo{}
	r := NewChangeRecorder(src, repo)
	src.snap = nicSnap(t0.Add(3*time.Hour), "eno1", nicDrop(0, 1), nicDrop(120, 2), nicDrop(7200, 1))
	repo.readFail = errors.New("库忙")
	r.OnSnapshot("c1")
	repo.readFail, repo.fail = nil, errors.New("写不进去")
	r.OnSnapshot("c1")
	if len(repo.events) != 0 {
		t.Fatalf("读不出、写不进时没有记录：%q", nicEvents(repo))
	}
	repo.fail = nil
	r.OnSnapshot("c1")
	want := []string{`0s _cluster/node/n1 {"nic":"eno1","spanSeconds":120,"times":3}`, `2h0m0s _cluster/node/n1 {"nic":"eno1","times":1}`}
	if got := nicEvents(repo); !slices.Equal(got, want) {
		t.Errorf("得到 %q", got)
	}
}

// 断着的时候采不到这台节点：记在这一段的起点、写明隔了多久；断开没连回来的写明；重启后仍认得出已经记过
func TestNICDrops_LooseAndStillDown(t *testing.T) {
	src, repo := &fakeSource{}, &storedRepo{}
	r := NewChangeRecorder(src, repo)
	loose := metrics.CarrierDrop{At: t0.Add(5 * time.Minute), After: t0, Times: 1}
	src.snap = nicSnap(t0.Add(6*time.Minute), "eno1", loose)
	r.OnSnapshot("c1")
	src.snap = nicSnap(t0.Add(30*time.Minute), "eno1", loose)
	r = NewChangeRecorder(src, repo) // 记录的时刻是这一段的起点，重启后也要认得出已经记过
	r.OnSnapshot("c1")
	down := nicSnap(t0.Add(time.Hour), "eno1", loose, nicDrop(3500, 1))
	since := t0.Add(3500 * time.Second)
	down.OTel.MetricsNodes[0].Networks[0].Up, down.OTel.MetricsNodes[0].Networks[0].Carrier.DownSince = false, &since
	src.snap = down
	r.OnSnapshot("c1")
	NewChangeRecorder(src, repo).OnSnapshot("c1")
	want := []string{`0s _cluster/node/n1 {"loose":true,"nic":"eno1","spanSeconds":300,"times":1}`, `58m20s _cluster/node/n1 {"down":true,"nic":"eno1","times":1}`}
	if got := nicEvents(repo); !slices.Equal(got, want) {
		t.Errorf("得到 %q", got)
	}
}

func TestDescribe_NodeNICDown(t *testing.T) {
	for detail, want := range map[string]string{
		`{"nic":"eno1","times":1}`:                                "eno1 断了 1 次",
		`{"nic":"eno1","times":3,"spanSeconds":600}`:              "eno1 在 10 分钟里断了 3 次",
		`{"nic":"eno1","times":1,"spanSeconds":300,"loose":true}`: "eno1 断了 1 次：之后 5 分钟采不到它，断开的时刻在这一段里",
		`{"nic":"eno1","times":1,"down":true}`:                    "eno1 断了 1 次|记下时还没连回来",
	} {
		title, sub := Describe(model.ChangeItem{Kind: KindNodeNICDown, Origin: OriginNone, Detail: []byte(detail)})
		if title != "节点的网卡断开过" || joined(sub) != want {
			t.Errorf("%s → %q %q", detail, title, sub)
		}
	}
	if !slices.Contains(Kinds, KindNodeNICDown) {
		t.Error("筛选的可选项里要有它")
	}
	if key := aiops.EntityKey("", "node", "n1"); key != "_cluster/node/n1" {
		t.Errorf("记在节点上：%s", key)
	}
}

func joined(sub []string) string {
	out := ""
	for i, s := range sub {
		if i > 0 {
			out += "|"
		}
		out += s
	}
	return out
}
