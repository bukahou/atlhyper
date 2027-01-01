package services

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/slo"
)

// twoEnvsSnap 应用 shop 的正式与开发（用同一个库名的数据库）、没写环境的 bots 调 shop 的正式
func twoEnvsSnap() *cluster.ClusterSnapshot {
	otel := &cluster.OTelSnapshot{APMTopology: &apm.Topology{}}
	service := func(ns, name, env string, rps float64) string {
		id := apm.ServiceNodeID(ns, name, env)
		otel.APMServices = append(otel.APMServices, apm.APMService{Namespace: ns, K8sNamespace: ns, Name: name, Environment: env, RPS: rps, SpanCount: 100, SuccessRate: 1})
		otel.APMTopology.Nodes = append(otel.APMTopology.Nodes, apm.TopologyNode{Id: id, Namespace: ns, Name: name, Environment: env, Type: "service", RPS: rps, SuccessRate: 1})
		return id
	}
	call := func(from, to string, rps float64) {
		otel.APMTopology.Edges = append(otel.APMTopology.Edges, apm.TopologyEdge{Source: from, Target: to, CallCount: int64(rps * 900), RPS: rps})
	}
	gw, media := service("shop", "shop-gateway", "production", 2), service("shop", "shop-media", "production", 3)
	devGW, devMedia := service("shop-dev", "shop-gateway-dev", "dev", 9), service("shop-dev", "shop-media-dev", "dev", 8)
	bots := service("bots", "bots-server", "", 1)
	otel.APMTopology.Nodes = append(otel.APMTopology.Nodes, apm.TopologyNode{Id: "mysql:shop", Name: "mysql:shop", Type: "database", RPS: 11, SuccessRate: 1})
	call(gw, media, 2)
	call(media, "mysql:shop", 3)
	call(devGW, devMedia, 7)
	call(devMedia, "mysql:shop", 8)
	call(bots, gw, 1)
	otel.SLOIngress = []slo.IngressSLO{{ServiceKey: "shop/shop-gateway", RPS: 0.5}}
	return &cluster.ClusterSnapshot{OTel: otel, Routes: []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/shop-gateway"}}}}
}

// boxText 一个框：「标题@环境 [列:块 …] 线 …」
func boxText(m *model.ServiceMapView, b model.ServiceMapBox) string {
	names := map[string]string{}
	for _, n := range m.Nodes {
		names[n.ID] = n.Name
		if n.Identity != nil {
			names[n.ID] = fmt.Sprintf("%s#%d", n.Identity.Short, n.Identity.Color)
		}
	}
	tiles, keys := []string{}, map[string]string{}
	for _, t := range b.Tiles {
		text := fmt.Sprintf("%d:%s", t.Column, names[t.NodeID])
		if t.Guest {
			text += "(别的框)"
		}
		if t.RPS != nil {
			text += fmt.Sprintf("=%v", *t.RPS)
		}
		tiles, keys[t.Key] = append(tiles, text), names[t.NodeID]
	}
	links := []string{}
	for _, l := range b.Links {
		links = append(links, keys[l.Source]+">"+keys[l.Target])
	}
	return fmt.Sprintf("%s@%s [%s] %s", b.Title, b.EnvGroup, strings.Join(tiles, " "), strings.Join(links, " "))
}

func TestServiceMapBoxes_PerAppAndEnvironment(t *testing.T) {
	q := NewServicesQuery(&querytest.SnapStore{Snap: twoEnvsSnap()}, nil)
	q.Colors = fixedColors{{App: "shop", Service: "shop-gateway"}: 1, {App: "shop", Service: "shop-media"}: 2}
	m, err := q.GetServiceMap(t.Context(), "c1", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, b := range m.Boxes {
		got = append(got, boxText(m, b))
	}
	want := []string{
		"shop@dev [0:gateway#1=9 1:media#2=8 2:mysql:shop=8] gateway#1>media#2 media#2>mysql:shop",
		"shop@production [0:bots-server#0(别的框)=1 0:shop.example.com=0.5 1:gateway#1=2 2:media#2=3 3:mysql:shop=3] shop.example.com>gateway#1 bots-server#0>gateway#1 gateway#1>media#2 media#2>mysql:shop",
		"bots@production [0:bots-server#0=1 1:gateway#1(别的框)=2] bots-server#0>gateway#1",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("得到\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if env := fmt.Sprintf("%q", m.Boxes[2].Environments); env != `[""]` {
		t.Errorf("没写环境的框：%s，want 只有一个空的环境名", env)
	}
}

func TestServiceMapBoxes_TroubleFirst(t *testing.T) {
	snap := twoEnvsSnap()
	m := serviceMap(snap, nil, nil)
	for i := range m.Nodes {
		if m.Nodes[i].Name == "bots-server" {
			m.Nodes[i].Status = model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceFailing}
		}
	}
	boxServices(m, snap, nil)
	if m.Boxes[0].Title != "bots" || m.Boxes[0].Tone != model.ToneCrit || m.Boxes[1].Tone != model.ToneOK {
		t.Errorf("出问题的框没排在最前，或把别的框也标红了：%s（%s）、%s（%s）", m.Boxes[0].ID, m.Boxes[0].Tone, m.Boxes[1].ID, m.Boxes[1].Tone)
	}
}

func TestServiceMapWithin(t *testing.T) {
	q := NewServicesQuery(&querytest.SnapStore{Snap: twoEnvsSnap()}, nil)
	m, _ := q.GetServiceMap(t.Context(), "c1", nil)
	dev := m.Within("dev")
	if len(dev.Nodes) != 3 || len(dev.Edges) != 2 || len(dev.Boxes) != 1 {
		t.Fatalf("开发：%d 块 %d 条线 %d 个框", len(dev.Nodes), len(dev.Edges), len(dev.Boxes))
	}
	for _, l := range dev.Boxes[0].Links {
		if e := dev.Edges[l.Edge]; e.Source != l.Source || e.Target != l.Target {
			t.Errorf("线 %s>%s 指到了 %s>%s", l.Source, l.Target, e.Source, e.Target)
		}
	}
	if len(m.Boxes) != 3 || m.Within("") != m {
		t.Error("原来的图被改了")
	}
}

// 没点过时看哪一块，每组环境各一个（空串 = 全部）：出问题的第一块；都正常时是排最前的框里最忙的服务。别的框的、数据库都不算
func TestServiceMapFocus(t *testing.T) {
	snap := twoEnvsSnap()
	focus := func(trouble map[string]model.Tone) string {
		m := serviceMap(snap, nil, nil)
		for i := range m.Nodes {
			if tone, ok := trouble[m.Nodes[i].Name]; ok {
				m.Nodes[i].Status.Tone = tone
			}
		}
		boxServices(m, snap, nil)
		out := []string{}
		for _, f := range m.Focus {
			at := slices.IndexFunc(m.Boxes, func(b model.ServiceMapBox) bool { return b.ID == f.Box })
			tile := slices.IndexFunc(m.Boxes[at].Tiles, func(x model.ServiceMapTile) bool { return x.Key == f.Tile })
			node := slices.IndexFunc(m.Nodes, func(n model.ServiceMapNode) bool { return n.ID == m.Boxes[at].Tiles[tile].NodeID })
			out = append(out, fmt.Sprintf("%q=%s/%s", f.EnvGroup, f.Box, m.Nodes[node].Name))
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		name    string
		trouble map[string]model.Tone
		want    string
	}{
		{"都正常", nil, `""=shop@dev/shop-gateway-dev "dev"=shop@dev/shop-gateway-dev "production"=shop@production/shop-media`},
		{"生产的变慢、没写环境的出错", map[string]model.Tone{"shop-gateway": model.ToneWarn, "bots-server": model.ToneCrit}, `""=bots@production/bots-server "production"=bots@production/bots-server "dev"=shop@dev/shop-gateway-dev`},
		{"只有数据库出错", map[string]model.Tone{"mysql:shop": model.ToneCrit}, `""=shop@dev/shop-gateway-dev "dev"=shop@dev/shop-gateway-dev "production"=shop@production/shop-media`},
	} {
		if got := focus(c.trouble); got != c.want {
			t.Errorf("%s：得到 %s\nwant %s", c.name, got, c.want)
		}
	}
	if m := (&model.ServiceMapView{}); len(focusOf(m)) != 0 || focusOf(m) == nil {
		t.Error("图上什么都没有时该是空的清单")
	}
}
