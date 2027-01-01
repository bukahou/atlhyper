package atlhyper_master_v2

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 数据库、集群外面的地址变慢或出错：源头写成它；说不准的不写

// ordersDB 几个服务用的同一个数据库；callers 各自一个请求调几次
func ordersDB(w *sceneWorld, callers map[string]float64) *sceneDependency {
	db := &sceneDependency{system: "mysql", name: "orders", address: "db.data.svc"}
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
		name: "预发与正式各有一套同名的库，正式的慢了",
		world: func(w *sceneWorld) {
			w.app("cart").uses = []*sceneUse{{on: &sceneDependency{system: "mysql", name: "orders", address: "db.data.svc"}, per: 2, ms: 6}}
			staging := &sceneDependency{system: "mysql", name: "orders", address: "db.staging.svc"}
			for _, name := range []string{"cart-staging", "billing-staging"} {
				w.add(&sceneApp{ns: "staging", name: name, want: 1, rps: 2, swing: 0.3, medianMs: 30, uses: []*sceneUse{{on: staging, per: 2, ms: 6}}})
			}
		},
		rows: 1, told: 2, studied: 1, blamed: "mysql:orders",
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").on.slower = during(p.broke, 25*time.Minute, 1, 40)
			p.endAfter(25 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			if b := s.rows[0].Blamed; b != nil && !b.OnlyCaller() {
				t.Errorf("预发的几个调用方不该数进来：%+v", b)
			}
		},
	},
	{
		name: "两个命名空间各用各的 Redis，同一刻都慢了", apart: []string{"cart", "billing"},
		world: func(w *sceneWorld) {
			w.app("cart").uses = []*sceneUse{{on: &sceneDependency{system: "redis", address: "redis.shop.svc"}, per: 3, ms: 2}}
			w.add(&sceneApp{ns: "pay", name: "billing", want: 2, rps: 3, swing: 0.3, medianMs: 30, uses: []*sceneUse{{on: &sceneDependency{system: "redis", address: "redis.pay.svc"}, per: 3, ms: 2}}})
		},
		play: func(p *detectionPlay) {
			for _, name := range []string{"cart", "billing"} {
				p.dependencyOn(name).on.slower = during(p.broke, 25*time.Minute, 1, 80)
			}
			p.endAfter(25 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			for _, r := range s.rows {
				if r.CoGroup != nil {
					t.Errorf("%s 合成了「%s」：%+v", r.Subject, r.CoGroup.Kind, r.CoGroup.Shared)
				}
				if b := r.Blamed; b == nil || !b.OnlyCaller() {
					t.Errorf("%s 该写成它自己那个 Redis 带的：%+v", r.Subject, b)
				}
			}
		},
	},
	{
		name: "两个命名空间用同一个地址的同一个库，写法不同",
		world: func(w *sceneWorld) {
			db := func(address string) []*sceneUse {
				return []*sceneUse{{on: &sceneDependency{system: "mysql", name: "orders", address: address}, per: 2, ms: 6}}
			}
			w.app("cart").uses = db("db.data.svc")
			w.add(&sceneApp{ns: "pay", name: "billing", want: 2, rps: 3, swing: 0.3, medianMs: 30, uses: db("db.data.svc.cluster.local")})
		},
		rows: 1, told: 3, studied: 1, kind: model.CoGroupKindDependency, inside: 2, blamed: "mysql:orders",
		play: func(p *detectionPlay) {
			for _, name := range []string{"cart", "billing"} {
				p.dependencyOn(name).on.slower = during(p.broke, 25*time.Minute, 1, 40)
			}
			p.endAfter(25 * time.Minute)
		},
	},
	{
		name: "应用没报地址：同一个命名空间里的认作同一个库，别的命名空间的不认", apart: []string{"cart", "billing"},
		world: func(w *sceneWorld) {
			w.add(&sceneApp{ns: "pay", name: "billing", want: 2, rps: 3, swing: 0.3, medianMs: 30})
			ordersDB(w, map[string]float64{"cart": 2, "catalog": 1, "billing": 2}).address = ""
		},
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").on.slower = during(p.broke, 25*time.Minute, 1, 40)
			p.endAfter(25 * time.Minute)
		},
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			i := slices.IndexFunc(s.rows, func(r *aiops.Incident) bool { return r.CoGroup != nil })
			if len(s.rows) != 2 || i < 0 || s.rows[i].CoGroup.Kind != model.CoGroupKindDependency || s.rows[i].CoGroup.Size != 2 {
				t.Errorf("cart 与 catalog 该是一件，billing 另是一件")
			}
		},
	},
	{
		name: "集群到外面断了，三个工作负载都连着外面同一个数据库",
		world: func(w *sceneWorld) {
			edgeWorld(12)(w)
			db := &sceneDependency{system: "mysql", name: "orders", address: "db.example.net"}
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
	},
	{
		name:  "同一分钟一起坏的几处各用各的 Redis：不说它们都调用同一个",
		world: redisWorld(map[string]string{"billing": "redis.pay.svc", "contacts": "redis.crm.svc", "gallery": "redis.media.svc"}),
		rows:  1, kind: model.CoGroupKindTogether, inside: 3, blamed: "-",
		play: func(p *detectionPlay) { p.outsidersDrop(20 * time.Minute) },
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			if shared := s.rows[0].CoGroup.Shared; shared != nil {
				t.Errorf("没有共同点，写成 %+v", shared)
			}
		},
	},
	{
		name:  "同一分钟一起坏的几处用同一个 Redis：说得出，并写明是哪一个",
		world: redisWorld(map[string]string{"billing": "redis.data.svc", "contacts": "redis.data", "gallery": "redis.data.svc.cluster.local"}),
		rows:  1, kind: model.CoGroupKindTogether, inside: 3, blamed: "-",
		play: func(p *detectionPlay) { p.outsidersDrop(20 * time.Minute) },
		check: func(t *testing.T, p *detectionPlay, s oneCauseSeen) {
			if shared := s.rows[0].CoGroup.Shared; shared == nil || shared.Kind != aiops.SharedDatabase || shared.Title() != "redis@redis.data" {
				t.Errorf("共同点 %+v", shared)
			}
		},
	},
	{
		name: "进程里的库每次启动换一个名字：重启之后变慢，不写成是它带的",
		world: func(w *sceneWorld) {
			w.app("cart").uses = []*sceneUse{{on: &sceneDependency{system: "h2", name: "0a1b2c3d-0000-4000-8000-000000000001"}, per: 3, ms: 2}}
		},
		rows: 1, blamed: "-",
		play: func(p *detectionPlay) {
			renamed := &sceneDependency{system: "h2", name: "0a1b2c3d-0000-4000-8000-000000000002", slower: during(p.broke, 25*time.Minute, 1, 80)}
			p.w.app("cart").uses = []*sceneUse{{on: renamed, per: 3, ms: 2}}
			p.endAfter(25 * time.Minute)
		},
		check: neededIncident,
	},
	{
		name: "进程里的库慢了：就是这个服务自己慢，不写成是它带的",
		world: func(w *sceneWorld) {
			w.app("cart").uses = []*sceneUse{{on: &sceneDependency{system: "h2", name: "main"}, per: 3, ms: 2}}
		},
		rows: 1, blamed: "-",
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").on.slower = during(p.broke, 25*time.Minute, 1, 80)
			p.endAfter(25 * time.Minute)
		},
		check: neededIncident,
	},
	{
		name:  "库名换过的数据库没有平时可比：不写成是它带的",
		world: func(w *sceneWorld) { ordersDB(w, map[string]float64{"cart": 2}) },
		rows:  1, blamed: "-",
		play: func(p *detectionPlay) {
			renamed := &sceneDependency{system: "mysql", name: "orders_v2", address: "db.data.svc", slower: during(p.broke, 25*time.Minute, 1, 40)}
			p.w.app("cart").uses = []*sceneUse{{on: renamed, per: 2, ms: 6}}
			p.endAfter(25 * time.Minute)
		},
		check: neededIncident,
	},
}

// neededIncident 反例里至少开了一起，才说明得了什么
func neededIncident(t *testing.T, _ *detectionPlay, s oneCauseSeen) {
	if len(s.rows) == 0 {
		t.Error("一起都没开，说明不了什么")
	}
}

// redisWorld 三个命名空间里互不相干的三个工作负载，各自调没有库名的 Redis；addresses 各写的地址
func redisWorld(addresses map[string]string) func(w *sceneWorld) {
	return func(w *sceneWorld) {
		edgeWorld(0)(w)
		for _, name := range outsiders {
			w.app(name).uses = []*sceneUse{{on: &sceneDependency{system: "redis", address: addresses[name]}, per: 3, ms: 2}}
		}
	}
}

// outsidersDrop 三个互不相干的工作负载同一分钟先后没就绪
func (p *detectionPlay) outsidersDrop(lasts time.Duration) {
	for i, name := range outsiders {
		p.drops(name, p.broke.Add(time.Duration(10*i)*time.Second), lasts)
	}
	p.endAfter(lasts)
}
