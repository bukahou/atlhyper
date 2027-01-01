package query

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

type fixedChanges struct {
	items []model.ChangeItem
	asked model.ChangeListQuery
	// nic 「节点的网卡断开过」的那几条，另问的时候给；askedNIC 那一次问的
	nic      []model.ChangeItem
	askedNIC model.ChangeListQuery
}

func (f *fixedChanges) ListChanges(_ context.Context, in model.ChangeListQuery) (*model.ChangeListResponse, error) {
	if slices.Equal(in.Kinds, []string{changes.KindNodeNICDown}) {
		f.askedNIC = in
		return &model.ChangeListResponse{Items: f.nic}, nil
	}
	f.asked = in
	return &model.ChangeListResponse{Items: f.items}, nil
}

type fixedEntryPath struct{ path *entrypath.Path }

func (f fixedEntryPath) ForIncident(context.Context, string, string, []string, *cluster.ClusterSnapshot) *entrypath.Path {
	return f.path
}

// 反复的入口事件：时间轴从这一轮的起点（第 2 段）算；这一轮开始前 12 分钟入口路径上组件的那次改动列在「有关」里，
// 写出它在这一轮开始之前多久（不只算进一句结论）；同一时刻与事件无关的改动放进折叠的那一组，同样写出早多久
func TestIncidentChain_ChangesShortlyBeforeRound(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 7, 3, 0, 0, time.UTC)
	round := time.Date(2026, 12, 7, 11, 11, 0, 0, time.UTC)
	last := time.Date(2026, 12, 7, 11, 37, 0, 0, time.UTC)
	end1, end2, end3 := t0.Add(7*time.Minute), round.Add(9*time.Minute), last.Add(8*time.Minute)
	ing := aiops.IncidentMember{EntityKey: "shop/ingress/web", EntityType: "ingress", Namespace: "shop", Name: "web"}
	detail := &aiops.IncidentDetail{
		Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateRecovery, StartedAt: t0, Recurrence: 2, RootCause: ing.EntityKey,
			Subject: ing.EntityKey, DurationS: int64(end3.Sub(t0) / time.Second)},
		Members:  []aiops.IncidentMember{ing},
		Segments: []aiops.IncidentSegment{{StartedAt: t0, EndedAt: &end1}, {StartedAt: round, EndedAt: &end2}, {StartedAt: last, EndedAt: &end3}},
	}
	detail.IncidentEpisodes = aiops.IncidentEpisodes{LastActiveAt: last, Episodes: 3, RoundStartedAt: round, RoundFirstEpisode: 2}
	item := func(ns, name string, at time.Time) model.ChangeItem {
		return model.ChangeItem{ID: name, At: at.UTC().Format(time.RFC3339), Kind: changes.KindRollout,
			Entity: model.ChangeEntity{Key: ns + "/deployment/" + name, Kind: "deployment", Namespace: ns, Name: name}, Detail: []byte("{}")}
	}
	src := &fixedChanges{items: []model.ChangeItem{
		item("edge", "tunnel", round.Add(-12*time.Minute)),  // 入口路径上声明的组件：这一轮开始前 12 分钟
		item("batch", "worker", round.Add(-12*time.Minute)), // 同一时刻、与事件无关
		item("edge", "tunnel", round.Add(-3*time.Hour)),     // 太早：不算「不久前」
		item("edge", "tunnel", last.Add(2*time.Minute)),     // 时间轴内
	}}
	src.nic = []model.ChangeItem{{Kind: changes.KindNodeNICDown, At: round.Add(-time.Minute).Format(time.RFC3339), Entity: model.ChangeEntity{Kind: "node", Name: "node-2"}, Detail: []byte(`{"nic":"eno1","times":3}`)}}
	q := NewAIOpsQuery(nil, &chainEngine{detail: detail}, nil, nil)
	q.changes = src
	q.entryPaths = fixedEntryPath{path: &entrypath.Path{Hosts: []string{"shop.example.com"},
		Declared: []model.EntryComponentView{{Namespace: "edge", Kind: "Deployment", Name: "tunnel", Note: "公网流量先经过它"}}}}

	c, err := q.GetIncidentChain(context.Background(), "inc-1", last.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if c.Window.From != round.Add(-8*time.Minute).UTC().Format(time.RFC3339) {
		t.Errorf("时间轴从这一轮的起点算：%s", c.Window.From)
	}
	if c.Round == nil || c.Round.FirstEpisode != 2 || c.Round.LastEpisode != 3 {
		t.Errorf("这一轮第 2–3 段：%+v", c.Round)
	}
	if c.ChangesBeforeSeconds != model.ChainChangesBeforeSeconds {
		t.Errorf("往前看多久随链给出：%d", c.ChangesBeforeSeconds)
	}
	var early *model.ChangeItem
	for i, ch := range c.Changes {
		if ch.Entity.Name == "tunnel" && ch.At == round.Add(-12*time.Minute).UTC().Format(time.RFC3339) {
			early = &c.Changes[i]
		}
	}
	if early == nil {
		t.Fatalf("这一轮开始前 12 分钟的那次改动要列在「有关」里：%+v", c.Changes)
	}
	if early.BeforeStartSeconds == nil || *early.BeforeStartSeconds != 12*60 || early.Related == nil {
		t.Errorf("写出开始前多久、为什么有关：%+v", early)
	}
	if len(c.Changes) != 2 {
		t.Errorf("有关的只有路径上的两次（太早的那次不列）：%+v", c.Changes)
	}
	if len(c.OtherChanges) != 1 || c.OtherChanges[0].Entity.Name != "worker" || c.OtherChanges[0].BeforeStartSeconds == nil || *c.OtherChanges[0].BeforeStartSeconds != 12*60 {
		t.Errorf("这一轮开始前不久、与事件无关的放进折叠的那一组，写出早多久：%+v", c.OtherChanges)
	}
	for _, ch := range append(append([]model.ChangeItem{}, c.Changes...), c.OtherChanges...) {
		if ch.At == last.Add(2*time.Minute).UTC().Format(time.RFC3339) && ch.BeforeStartSeconds != nil {
			t.Errorf("开始之后的不写「开始前」：%+v", ch)
		}
	}
	if n := c.Brief.Nearby; len(n) != 1 || n[0].Code != "incident.nic_dropped" || n[0].Params["node"] != "node-2" || n[0].Params["count"] != 3 {
		t.Errorf("这一轮开始前一分钟别的节点断过网，要写出来：%+v", n)
	}
	if from, to := src.askedNIC.From, src.askedNIC.To; !from.Equal(round.Add(-5*time.Minute)) || !to.Equal(round.Add(5*time.Minute)) {
		t.Errorf("网口断线看这一轮开始前后五分钟：%v 到 %v", from, to)
	}
	if !src.asked.From.Equal(round.Add(-24 * time.Hour)) {
		t.Errorf("变更从这一轮开始前 24 小时取：%v", src.asked.From)
	}
}
