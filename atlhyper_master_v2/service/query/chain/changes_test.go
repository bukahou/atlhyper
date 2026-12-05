package chain

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
)

func change(kind, ns, name string, at time.Time, detail string) model.ChangeItem {
	return model.ChangeItem{ID: kind + name + at.String(), At: at.UTC().Format(time.RFC3339), Kind: kind,
		Entity: model.ChangeEntity{Key: ns + "/deployment/" + name, Kind: "deployment", Namespace: ns, Name: name}, Detail: []byte(detail)}
}

func codes(ps []model.Phrase) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.Code)
	}
	return out
}

// 窗口内的变更放进链；结论：源头起点前 30 分钟内同命名空间有发布 → 点名；开始前 24 小时没发布 → 说没有；窗口里什么都没有 → 说没有
func TestWithChanges(t *testing.T) {
	c := &model.IncidentChain{Window: model.ChainWindow{From: t0.Add(-8 * time.Minute).Format(time.RFC3339), To: t0.Add(25 * time.Minute).Format(time.RFC3339)}}
	onset := t0
	items := []model.ChangeItem{
		change(changes.KindRollout, "shop", "checkout", t0.Add(-10*time.Minute), "{}"),            // 起点前 10 分钟、同命名空间：点名
		change(changes.KindScale, "shop", "web", t0.Add(5*time.Minute), "{}"),                     // 窗口内
		change(changes.KindRollout, "other", "x", t0.Add(-20*time.Hour), "{}"),                    // 24 小时内、别的命名空间
		change(changes.KindCommand, "shop", "api", t0.Add(-50*time.Minute), `{"action":"scale"}`), // 不是发布
	}
	WithChanges(c, items, &onset, t0, "shop", time.Time{}, nil)
	if len(c.Changes) != 1 || c.Changes[0].Entity.Name != "web" {
		t.Errorf("时间轴内只有调副本那一条（起点前 10 分钟的发布在时间轴外，只进结论）：%+v", c.Changes)
	}
	got := codes(c.ChangeSummary)
	if len(got) != 1 || got[0] != insight.CodeChangesDeployBeforeOnset || c.ChangeSummary[0].Params["name"] != "checkout" {
		t.Errorf("结论：%v %+v", got, c.ChangeSummary)
	}

	quiet := &model.IncidentChain{Window: c.Window}
	WithChanges(quiet, nil, &onset, t0, "shop", time.Time{}, nil)
	if got := codes(quiet.ChangeSummary); len(got) != 2 || got[0] != insight.CodeChangesNoneInWindow || got[1] != insight.CodeChangesNoDeploy24h || quiet.Changes == nil {
		t.Errorf("什么都没有：%v %+v", got, quiet.Changes)
	}

	// 方案换镜像也算发布
	img := &model.IncidentChain{Window: c.Window}
	WithChanges(img, []model.ChangeItem{change(changes.KindCommand, "shop", "api", t0.Add(-5*time.Minute), `{"action":"update_image"}`)}, &onset, t0, "shop", time.Time{}, nil)
	if got := codes(img.ChangeSummary); len(got) != 1 || got[0] != insight.CodeChangesDeployBeforeOnset {
		t.Errorf("AtlHyper 换镜像：%v", got)
	}
}

// 时间段里 AtlHyper 重启过（记录可能有缺口）：不说「没有变更」「没有发布」，改说重启过；点名的发布照常
func TestWithChanges_RecordingGap(t *testing.T) {
	onset := t0
	window := model.ChainWindow{From: t0.Add(-8 * time.Minute).Format(time.RFC3339), To: t0.Add(25 * time.Minute).Format(time.RFC3339)}
	quiet := &model.IncidentChain{Window: window}
	WithChanges(quiet, nil, &onset, t0, "shop", t0.Add(-3*time.Hour), nil)
	if got := codes(quiet.ChangeSummary); len(got) != 1 || got[0] != insight.CodeChangesRecordingGap || quiet.ChangeSummary[0].Params["at"] != t0.Add(-3*time.Hour).UTC().Format(time.RFC3339) {
		t.Errorf("重启过：%v %+v", got, quiet.ChangeSummary)
	}
	// 重启在开始前 24 小时之外：照常下结论
	old := &model.IncidentChain{Window: window}
	WithChanges(old, nil, &onset, t0, "shop", t0.Add(-30*time.Hour), nil)
	if got := codes(old.ChangeSummary); len(got) != 2 {
		t.Errorf("重启早于回看范围：%v", got)
	}
}

// 变更按主体与依赖分两组：与这起事件的对象有关的默认列出，其余折叠；同一个对象一分钟内的两次发布合成一行（改动的项合起来）
func TestWithChanges_RelatedAndMerged(t *testing.T) {
	c := &model.IncidentChain{Window: model.ChainWindow{From: t0.Add(-8 * time.Minute).Format(time.RFC3339), To: t0.Add(25 * time.Minute).Format(time.RFC3339)}}
	items := []model.ChangeItem{
		change(changes.KindRollout, "shop", "checkout", t0.Add(time.Minute), `{"resourcesChanged":true}`),
		change(changes.KindRollout, "shop", "checkout", t0.Add(time.Minute+20*time.Second), `{}`),
		change(changes.KindRollout, "shop", "payment", t0.Add(2*time.Minute), `{"images":[{"container":"a"}]}`),
		change(changes.KindRollout, "prod", "web", t0.Add(3*time.Minute), `{}`),
		change(changes.KindScale, "sandbox", "x", t0.Add(4*time.Minute), `{}`),
	}
	related := map[string]bool{"shop/deployment/checkout": true, "shop/deployment/payment": true}
	WithChanges(c, items, nil, t0, "shop", time.Time{}, related)
	names := []string{}
	for _, ch := range c.Changes {
		names = append(names, ch.Entity.Name+":"+string(ch.Detail))
	}
	if len(c.Changes) != 2 || len(c.OtherChanges) != 2 {
		t.Fatalf("有关的 2 条、其余 2 条：%v / %d", names, len(c.OtherChanges))
	}
	if c.Changes[1].Entity.Name != "checkout" || string(c.Changes[1].Detail) != `{"resourcesChanged":true}` || c.Changes[1].At != items[0].At {
		t.Errorf("同一次同步的两行合成一行（取先到的时刻，改动的项合起来）：%v", names)
	}
}

// 入口与外部探测那几行的域名、开立事件的告警条件与自带检测：这些设置改了也算与事件有关
func TestRelatedKeys_SettingObjects(t *testing.T) {
	c := &model.IncidentChain{Lanes: []model.ChainLane{
		{Entity: model.ChainEntity{Key: "_cluster/external/shop.example.com", Kind: "external", Name: "shop.example.com", Host: "shop.example.com"}},
		{Entity: model.ChainEntity{Key: "shop/ingress/web", Kind: "ingress", Namespace: "shop", Name: "web", Host: "shop.example.com"}},
	}}
	related := RelatedKeys(c, "shop/ingress/web", nil)
	AddSettingKeys(related, "cond-1", &aiops.IncidentDetector{Key: "probe_down", Target: "api.example.com"})
	for _, k := range []string{"_cluster/host/shop.example.com", "_cluster/alert_condition/cond-1", "_cluster/detector/probe_down", "_cluster/host/api.example.com"} {
		if !related[k] {
			t.Errorf("缺 %s：%v", k, related)
		}
	}
}
