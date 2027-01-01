package chain

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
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
	WithChanges(c, items, &onset, t0, "shop", time.Time{}, nil, nil)
	if len(c.Changes) != 2 || c.Changes[0].Entity.Name != "web" || c.Changes[1].Entity.Name != "checkout" || c.Changes[1].BeforeStartSeconds == nil || *c.Changes[1].BeforeStartSeconds != 600 {
		t.Errorf("时间轴内的调副本，加上开始前 10 分钟的发布（在时间轴外，但不久前、有关，列出来并写出早多久）：%+v", c.Changes)
	}
	got := codes(c.ChangeSummary)
	if len(got) != 1 || got[0] != phrases.CodeChangesDeployBeforeOnset || c.ChangeSummary[0].Params["name"] != "checkout" {
		t.Errorf("结论：%v %+v", got, c.ChangeSummary)
	}

	quiet := &model.IncidentChain{Window: c.Window}
	WithChanges(quiet, nil, &onset, t0, "shop", time.Time{}, nil, nil)
	if got := codes(quiet.ChangeSummary); len(got) != 2 || got[0] != phrases.CodeChangesNoneInWindow || got[1] != phrases.CodeChangesNoDeploy24h || quiet.Changes == nil {
		t.Errorf("什么都没有：%v %+v", got, quiet.Changes)
	}

	// 方案换镜像也算发布
	img := &model.IncidentChain{Window: c.Window}
	WithChanges(img, []model.ChangeItem{change(changes.KindCommand, "shop", "api", t0.Add(-5*time.Minute), `{"action":"update_image"}`)}, &onset, t0, "shop", time.Time{}, nil, nil)
	if got := codes(img.ChangeSummary); len(got) != 1 || got[0] != phrases.CodeChangesDeployBeforeOnset {
		t.Errorf("AtlHyper 换镜像：%v", got)
	}
}

// 时间段里 AtlHyper 重启过（记录可能有缺口）：不说「没有变更」「没有发布」，改说重启过；点名的发布照常
func TestWithChanges_RecordingGap(t *testing.T) {
	onset := t0
	window := model.ChainWindow{From: t0.Add(-8 * time.Minute).Format(time.RFC3339), To: t0.Add(25 * time.Minute).Format(time.RFC3339)}
	quiet := &model.IncidentChain{Window: window}
	WithChanges(quiet, nil, &onset, t0, "shop", t0.Add(-3*time.Hour), nil, nil)
	if got := codes(quiet.ChangeSummary); len(got) != 1 || got[0] != phrases.CodeChangesRecordingGap || quiet.ChangeSummary[0].Params["at"] != t0.Add(-3*time.Hour).UTC().Format(time.RFC3339) {
		t.Errorf("重启过：%v %+v", got, quiet.ChangeSummary)
	}
	// 重启在开始前 24 小时之外：照常下结论
	old := &model.IncidentChain{Window: window}
	WithChanges(old, nil, &onset, t0, "shop", t0.Add(-30*time.Hour), nil, nil)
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
	WithChanges(c, items, nil, t0, "shop", time.Time{}, related, nil)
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

// 开始前不久（时间轴起点之前、开始前 ChainChangesBeforeSeconds 之内）与事件无关的：放进折叠的那一组并写出早多久；更早的照旧不列
func TestWithChanges_UnrelatedShortlyBeforeFolded(t *testing.T) {
	c := &model.IncidentChain{Window: model.ChainWindow{From: t0.Add(-8 * time.Minute).Format(time.RFC3339), To: t0.Add(25 * time.Minute).Format(time.RFC3339)}}
	items := []model.ChangeItem{
		change(changes.KindRollout, "edge", "gateway", t0.Add(-12*time.Minute), "{}"), // 开始前 12 分钟、无关
		change(changes.KindRollout, "shop", "web", t0.Add(-20*time.Minute), "{}"),     // 开始前 20 分钟、有关
		change(changes.KindScale, "batch", "worker", t0.Add(-45*time.Minute), "{}"),   // 太早
	}
	WithChanges(c, items, nil, t0, "shop", time.Time{}, map[string]bool{"shop/deployment/web": true}, nil)
	if len(c.Changes) != 1 || c.Changes[0].Entity.Name != "web" || c.Changes[0].BeforeStartSeconds == nil || *c.Changes[0].BeforeStartSeconds != 1200 {
		t.Errorf("有关的照旧列在外面：%+v", c.Changes)
	}
	if len(c.OtherChanges) != 1 || c.OtherChanges[0].Entity.Name != "gateway" || c.OtherChanges[0].BeforeStartSeconds == nil || *c.OtherChanges[0].BeforeStartSeconds != 720 {
		t.Errorf("无关的进折叠那一组、写出早多久，太早的不列：%+v", c.OtherChanges)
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

// 入口事件：路径上的组件（声明的、网关背后的）的变更算有关，带上为什么；没有理由的照旧（其余事件的关联规则不变）
func TestWithEntryPath(t *testing.T) {
	window := model.ChainWindow{From: t0.Add(-8 * time.Minute).Format(time.RFC3339), To: t0.Add(25 * time.Minute).Format(time.RFC3339)}
	items := []model.ChangeItem{
		change(changes.KindRollout, "edge", "tunnel", t0.Add(-2*time.Minute), "{}"), // 隧道：故障前 2 分钟滚动更新
		change(changes.KindRollout, "shop", "web", t0.Add(time.Minute), "{}"),       // 主体背后的工作负载
		change(changes.KindScale, "batch", "worker", t0.Add(3*time.Minute), "{}"),   // 无关
	}
	related := map[string]bool{"shop/deployment/web": true}
	declared := model.NewPhrase(phrases.CodeChangesRelatedEntryDeclaredNote, map[string]any{"note": "公网流量先经过它"})

	// 没有声明：隧道仍在折叠里
	c := &model.IncidentChain{Window: window}
	WithChanges(c, items, nil, t0, "shop", time.Time{}, related, nil)
	WithEntryPath(c, map[string]model.Phrase{})
	if len(c.Changes) != 1 || c.Changes[0].Entity.Name != "web" || c.Changes[0].Related != nil || len(c.OtherChanges) != 2 {
		t.Errorf("没有声明时照旧：%+v / %+v", c.Changes, c.OtherChanges)
	}

	// 声明了隧道：它进「有关」并写出为什么；按时间倒序
	c = &model.IncidentChain{Window: window}
	WithChanges(c, items, nil, t0, "shop", time.Time{}, related, nil)
	WithEntryPath(c, map[string]model.Phrase{"edge/deployment/tunnel": declared})
	if len(c.Changes) != 2 || c.Changes[0].Entity.Name != "web" || c.Changes[1].Entity.Name != "tunnel" {
		t.Fatalf("隧道进有关、时间倒序：%+v", c.Changes)
	}
	if r := c.Changes[1].Related; r == nil || r.Code != phrases.CodeChangesRelatedEntryDeclaredNote || r.Params["note"] != "公网流量先经过它" {
		t.Errorf("写出为什么有关：%+v", r)
	}
	if c.Changes[0].Related != nil {
		t.Error("主体背后的工作负载照旧，不另写理由")
	}
	if len(c.OtherChanges) != 1 || c.OtherChanges[0].Entity.Name != "worker" {
		t.Errorf("其余的仍折叠：%+v", c.OtherChanges)
	}
}
