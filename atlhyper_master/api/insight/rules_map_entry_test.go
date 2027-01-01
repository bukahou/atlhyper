package insight

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// 入口方块按 SLO 判红时（方块的颜色），顶上那句不说「都正常」，点出入口
func TestMapInsight_EntryOverTargetNotAllOK(t *testing.T) {
	g := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{
			{ID: "entry:shop.example.com", Kind: "entry", Name: "shop.example.com", Status: model.ViewStatus{Tone: model.ToneCrit, Code: model.EntryErrorsOverTarget}},
			{ID: "shop/gateway", Kind: "service", Name: "gateway", Namespace: "shop", Status: stOK},
		},
		Edges: []model.ServiceMapEdge{{Source: "entry:shop.example.com", Target: "shop/gateway", RPS: 4, Tone: model.ToneOK}},
	})
	if g.Headline.Code != phrases.CodeMapEntriesOverTarget || g.Tone != model.ToneCrit {
		t.Fatalf("入口超出目标：%s %+v", g.Tone, g.Headline)
	}
	if g.Headline.Params["count"] != 1 || g.Headline.Params["first"] != "shop.example.com" {
		t.Errorf("几个入口、先看哪个：%+v", g.Headline.Params)
	}
}

// 方块自己出问题时，整句的轻重把线也算进去：方块是 warn、线是 crit ⇒ 整句 crit
func TestMapInsight_ToneCountsEdges(t *testing.T) {
	g := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{
			{ID: "shop/gateway", Kind: "service", Name: "gateway", Namespace: "shop", Status: model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceSlow}},
			{ID: "shop/payment", Kind: "service", Name: "payment", Namespace: "shop", Status: stOK},
		},
		Edges: []model.ServiceMapEdge{{Source: "shop/gateway", Target: "shop/payment", RPS: 1, Tone: model.ToneCrit}},
	})
	if g.Headline.Code != phrases.CodeMapTrouble || g.Tone != model.ToneCrit {
		t.Errorf("方块 warn、线 crit：%s %+v", g.Tone, g.Headline)
	}
	// 对照：线都正常时仍按方块
	warn := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{{ID: "shop/gateway", Kind: "service", Name: "gateway", Namespace: "shop", Status: model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceSlow}}},
	})
	if warn.Tone != model.ToneWarn {
		t.Errorf("只有方块 warn：%s", warn.Tone)
	}
}
