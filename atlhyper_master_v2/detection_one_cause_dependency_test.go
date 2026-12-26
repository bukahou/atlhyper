package atlhyper_master_v2

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// 数据库、集群外面的地址变慢或出错：源头写成它；说不准的不写

// ordersDB 几个服务用的同一个数据库；callers 各自一个请求调几次
func ordersDB(w *sceneWorld, callers map[string]float64) *sceneDependency {
	db := &sceneDependency{system: "mysql", name: "orders"}
	for _, a := range w.apps {
		if per := callers[a.name]; per > 0 {
			a.uses = append(a.uses, &sceneUse{on: db, per: per, ms: 6})
		}
	}
	return db
}

// dependencyOn 这个应用用的第一处
func (p *detectionPlay) dependencyOn(name string) *sceneUse { return p.w.app(name).uses[0] }

// after 再放一阵、好了、再放一阵
func (p *detectionPlay) endAfter(bad time.Duration) {
	p.live(bad)
	p.healed = time.Now()
	p.live(30 * time.Minute)
}

var dependencyCases = []oneCauseCase{
	{
		name:  "一个后端的数据库慢了，调用它的网关跟着慢",
		world: func(w *sceneWorld) { ordersDB(w, map[string]float64{"orders": 2}); w.app("checkout").waits = true },
		rows:  1, told: 2, studied: 1, blamed: "mysql:orders",
		play: func(p *detectionPlay) {
			p.dependencyOn("orders").on.slower = during(p.broke, 25*time.Minute, 1, 40)
			p.endAfter(25 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			if b := s.rows[0].Blamed; b != nil && (!b.OnlyCaller() || b.Failing) {
				t.Errorf("只看得到这一个调用方、是变慢：%+v", b)
			}
			if roles := p.spreadOf(s.rows[0].ID); roles["mysql:orders"] != model.SpreadSource {
				t.Errorf("故障链里数据库该是源头：%v", roles)
			}
		},
	},
	{
		name: "几个服务用的同一个数据库慢了",
		world: func(w *sceneWorld) {
			w.add(&sceneApp{ns: "pay", name: "billing", want: 2, rps: 3, swing: 0.3, medianMs: 30})
			ordersDB(w, map[string]float64{"cart": 2, "catalog": 1, "billing": 2})
		},
		rows: 1, told: 3, studied: 1, kind: model.CoGroupKindDependency, inside: 3, blamed: "mysql:orders",
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").on.slower = during(p.broke, 25*time.Minute, 1, 40)
			p.endAfter(25 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			roles := p.spreadOf(s.rows[0].ID)
			for name, role := range roles {
				if (role == model.SpreadSource) != (name == "mysql:orders") {
					t.Errorf("%s 写成 %q：%v", name, role, roles)
				}
			}
		},
	},
	{
		name: "集群外面的支付接口开始报错，两个调用它的一起失败",
		world: func(w *sceneWorld) {
			outside := &sceneDependency{host: "pay.example.net"}
			w.add(&sceneApp{ns: "pay", name: "billing", want: 2, rps: 3, swing: 0.3, medianMs: 30, uses: []*sceneUse{{on: outside, per: 1, ms: 40}}})
			w.app("cart").uses = []*sceneUse{{on: outside, per: 1, ms: 40}}
		},
		rows: 1, told: 3, studied: 1, kind: model.CoGroupKindDependency, inside: 2, blamed: "pay.example.net",
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").on.fails = during(p.broke, 25*time.Minute, 0, 0.4)
			p.endAfter(25 * time.Minute)
		},
	},
	{
		name:  "只有一个服务自己的查询变慢，别的用同一个数据库的照旧",
		world: func(w *sceneWorld) { ordersDB(w, map[string]float64{"cart": 2, "catalog": 1, "orders": 2}) },
		rows:  1, blamed: "-",
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").own = during(p.broke, 25*time.Minute, 1, 40)
			p.endAfter(25 * time.Minute)
		},
	},
	{
		name:  "服务自己的代码变慢，数据库照旧",
		world: func(w *sceneWorld) { ordersDB(w, map[string]float64{"cart": 2}) },
		rows:  1, blamed: "-",
		play: func(p *detectionPlay) {
			p.w.app("cart").slower = during(p.broke, 25*time.Minute, 1, 6)
			p.endAfter(25 * time.Minute)
		},
	},
	{
		name:  "数据库慢了一倍，没有哪个服务受影响：不告诉人",
		world: func(w *sceneWorld) { ordersDB(w, map[string]float64{"cart": 1, "catalog": 1}) },
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").on.slower = during(p.broke, 25*time.Minute, 1, 2)
			p.endAfter(25 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			if len(s.rows) != 0 || len(s.told) != 0 {
				t.Errorf("没人受影响却开了 %d 起、发了 %d 条", len(s.rows), len(s.told))
			}
		},
	},
	{
		name: "集群到外面断了，三个工作负载都连着外面同一个数据库",
		world: func(w *sceneWorld) {
			edgeWorld(12)(w)
			db := &sceneDependency{system: "mysql", name: "orders"}
			for _, name := range outsiders {
				w.app(name).uses = []*sceneUse{{on: db, per: 2, ms: 6}}
			}
		},
		rows: 1, told: 4, studied: 1, kind: model.CoGroupKindTogether, inside: 16,
		play: func(p *detectionPlay) {
			p.dependencyOn("billing").on.fails = during(p.broke, 25*time.Minute, 0, 1)
			p.outsideGone(25 * time.Minute)
			p.endAfter(25 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			head := s.rows[slices.IndexFunc(s.rows, func(r *aiops.Incident) bool { return r.CoGroup != nil })]
			if head.CoGroup.Shared == nil && head.CoGroup.Kind == model.CoGroupKindTogether {
				t.Log("隧道不调数据库，说不出共同点")
			}
		},
	},
}
