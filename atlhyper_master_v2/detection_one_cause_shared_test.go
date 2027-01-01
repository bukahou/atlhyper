package atlhyper_master_v2

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 一起坏的几处都在同一个命名空间里：每一处（含打不开的入口背后的）都在才说

// shopAndPress 一个命名空间里两个不对外的，另一个命名空间里一个对外的
func shopAndPress(w *sceneWorld) {
	for _, a := range []sceneApp{{ns: "shop", name: "stock"}, {ns: "shop", name: "coupon"}, {ns: "press", name: "blog", host: "blog.example.com"}} {
		a.want, a.rps, a.swing, a.medianMs = 1, 0.4, 0.3, 40
		w.add(&a)
	}
}

// saysNamespace 合成的那一行与发出去的通知都写着「都在这个命名空间里」；空 = 哪里都不许写
func saysNamespace(t *testing.T, s oneCauseSeen, namespace string) {
	t.Helper()
	shared, got := s.rows[0].CoGroup.Shared, ""
	if shared != nil && shared.Kind == aiops.SharedNamespace {
		got = shared.Name
	}
	if got != namespace {
		t.Errorf("页面上的共同点 %+v，该是 %q", shared, namespace)
	}
	for _, l := range s.told {
		if text := fmt.Sprint(l.detail); strings.Contains(text, "同一分钟一起坏了") && strings.Contains(text, "都在命名空间") != (namespace != "") {
			t.Errorf("通知里的共同点写错了：%s", text)
		}
	}
}

var sharedCases = []oneCauseCase{
	{
		name: "两处在一个命名空间，另一处在别处、先看到的是它的入口打不开：不说它们都在一个命名空间里", world: shopAndPress,
		rows: 1, kind: model.CoGroupKindTogether, inside: 3, blamed: "-",
		play: func(p *detectionPlay) {
			for i, name := range []string{"stock", "coupon", "blog"} {
				p.drops(name, p.broke.Add(time.Duration(20*i)*time.Second), 20*time.Minute)
			}
			p.live(12 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) { saysNamespace(t, s, "") },
	},
	{
		name: "两处在一个命名空间，同时从外面打不开的入口在别处：也不说", world: shopAndPress,
		rows: 1, kind: model.CoGroupKindTogether, inside: 3, blamed: "-",
		play: func(p *detectionPlay) {
			for _, name := range []string{"stock", "coupon"} {
				p.drops(name, p.broke, 20*time.Minute)
			}
			p.w.cutOff = during(p.broke, 20*time.Minute, 0, 1)
			p.live(12 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) { saysNamespace(t, s, "") },
	},
	{
		name: "几处与打不开的入口都在一个命名空间：说得出是哪一个",
		world: func(w *sceneWorld) {
			shopAndPress(w)
			w.app("blog").ns = "shop"
		},
		rows: 1, kind: model.CoGroupKindTogether, inside: 3, blamed: "-",
		play: func(p *detectionPlay) {
			for i, name := range []string{"stock", "coupon", "blog"} {
				p.drops(name, p.broke.Add(time.Duration(20*i)*time.Second), 20*time.Minute)
			}
			p.live(12 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) { saysNamespace(t, s, "shop") },
	},
}
