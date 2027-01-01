package atlhyper_master_v2

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 几处说成一件：该合的合了没有，不相干的有没有混进来，源头说得对不对

// oomFrom 每个 Pod 从 at 起跑一会儿就被系统终止
func (p *detectionPlay) oomFrom(name string, at time.Time) {
	p.w.app(name).everyPod(func(before podLife) podLife { return dies(at, 20*time.Second, 8*time.Second, "OOMKilled", before) })
}

// theThree 三个命名空间里互不相干的三个，从 at 起 lasts 这么久没就绪，前后各差 gap
func (p *detectionPlay) theThree(at time.Time, gap, lasts time.Duration) {
	for i, name := range outsiders {
		p.drops(name, at.Add(time.Duration(i)*gap), lasts-time.Duration(i)*gap)
	}
}

func (p *detectionPlay) goneAfter(bad time.Duration) {
	p.live(bad - 10*time.Second)
	rows, _, err := p.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{ClusterID: p.c.id, From: p.broke.Add(-6 * time.Hour), Grouped: true, Expected: aiops.ExpectedExclude, Limit: 100})
	p.must(err)
	p.worst = rows
	p.healed = time.Now()
	for _, a := range p.w.apps { // 还没起来的换成好的
		if slices.ContainsFunc(a.pods, func(pod *scenePod) bool { return !p.w.serving(pod, p.healed) }) {
			a.release(p.healed, nil)
			a.replaceAll(p.healed)
		}
	}
	p.live(30 * time.Minute)
}

var joinedCases = []claimCase{
	{
		name: "两分钟里三件不相干的：一个内存超限、一个拉不到镜像、一个开始报错", world: edgeWorld(1),
		causes: []claimCause{{hit: []string{"billing"}}, {hit: []string{"catalog"}}, {hit: []string{"gallery"}}},
		play: func(p *detectionPlay) {
			p.oomFrom("billing", p.broke)
			p.w.app("catalog").release(p.broke.Add(30*time.Second), neverPulls)
			p.w.app("gallery").rps, p.w.app("gallery").fails = 3, steps(p.broke.Add(time.Minute), 0.002, 0.3)
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name: "两分钟里三件不相干的：都是没就绪，两个是老毛病", world: edgeWorld(1),
		causes: []claimCause{{hit: []string{"billing"}}, {hit: []string{"contacts"}}, {hit: []string{"cart"}}},
		play: func(p *detectionPlay) {
			p.broke = time.Now()
			for round := range 4 { // 两个平时就隔一个多小时断几分钟，各断各的
				p.drops("billing", time.Now().Add(time.Duration(round)*3*time.Minute), 6*time.Minute)
				p.live(20 * time.Minute)
				p.drops("contacts", time.Now(), 6*time.Minute)
				p.live(5 * time.Minute)
				p.steady(50 * time.Minute)
			}
			p.broke = time.Now()
			p.drops("billing", p.broke, 25*time.Minute)
			p.drops("contacts", p.broke.Add(40*time.Second), 25*time.Minute)
			p.drops("cart", p.broke.Add(80*time.Second), 25*time.Minute)
			p.goneAfter(25 * time.Minute)
		},
	},
	{
		name: "两个服务的数据库慢了，同一分钟另外两个各自坏了",
		world: func(w *sceneWorld) {
			edgeWorld(1)(w)
			w.app("billing").rps = 3
			ordersDB(w, map[string]float64{"cart": 2, "billing": 2})
		},
		causes: []claimCause{{hit: []string{"cart", "billing"}, source: "mysql:orders"}, {hit: []string{"catalog"}}, {hit: []string{"gallery"}}},
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").on.slower = during(p.broke, 30*time.Minute, 1, 40)
			p.oomFrom("catalog", p.broke.Add(20*time.Second))
			p.drops("gallery", p.broke.Add(70*time.Second), 29*time.Minute)
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name: "三处一起断，一分半之后旁边一个不相干的内存超限", world: edgeWorld(1),
		causes: []claimCause{{hit: outsiders, source: "?"}, {hit: []string{"catalog"}}},
		play: func(p *detectionPlay) {
			p.theThree(p.broke, 10*time.Second, 30*time.Minute)
			p.oomFrom("catalog", p.broke.Add(90*time.Second))
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name: "三处一起断，六分钟之后旁边一个不相干的内存超限", world: edgeWorld(1),
		causes: []claimCause{{hit: outsiders, source: "?"}, {hit: []string{"catalog"}}},
		play: func(p *detectionPlay) {
			p.theThree(p.broke, 10*time.Second, 30*time.Minute)
			p.oomFrom("catalog", p.broke.Add(6*time.Minute))
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name: "三处一起断，第三处是入口先发现的",
		world: func(w *sceneWorld) {
			edgeWorld(1)(w)
			w.app("gallery").host = "gallery.example.com"
		},
		causes: []claimCause{{hit: outsiders, source: "?"}},
		play: func(p *detectionPlay) {
			p.theThree(p.broke, 40*time.Second, 30*time.Minute)
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name: "四处一起断，两两互相调用",
		world: func(w *sceneWorld) {
			edgeWorld(1)(w)
			w.app("billing").host, w.app("billing").calls = "billing.example.com", map[string]float64{"contacts": 0.8}
			w.app("gallery").host, w.app("gallery").calls = "gallery.example.com", map[string]float64{"cart": 0.8}
		},
		causes: []claimCause{{hit: []string{"billing", "contacts", "gallery", "cart"}, source: "?"}},
		play: func(p *detectionPlay) {
			for i, name := range []string{"contacts", "cart", "billing", "gallery"} {
				p.drops(name, p.broke.Add(time.Duration(i)*25*time.Second), 30*time.Minute)
			}
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name: "同一个原因，三处前后差四分钟", world: edgeWorld(1),
		causes: []claimCause{{hit: outsiders, source: "?"}},
		play: func(p *detectionPlay) {
			p.theThree(p.broke, 2*time.Minute, 30*time.Minute)
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name: "合成一件之后，里面一个另有原因：先坏的先好，它五十分钟后还没好", world: edgeWorld(1),
		causes: []claimCause{{hit: outsiders, source: "?"}},
		play: func(p *detectionPlay) {
			p.theThree(p.broke, 20*time.Second, 12*time.Minute)
			p.oomFrom("contacts", p.broke.Add(3*time.Minute))
			p.live(62 * time.Minute)
			p.healed = time.Now()
		},
		check: func(p *detectionPlay, s oneCauseSeen) []string {
			for _, l := range s.told {
				if text := fmt.Sprint(l.detail); l.at.Sub(p.broke) > 13*time.Minute && strings.Contains(text, "contacts") && strings.Contains(text, "内存") {
					return nil
				}
			}
			return []string{"剩下的 contacts 是内存超限反复被终止，之后没有一条写出来"}
		},
	},
	{
		name:   "同一次同步发了四个：一个拉不到镜像，一个变慢，两个好着",
		causes: []claimCause{{hit: []string{"catalog", "orders"}}},
		world: func(w *sceneWorld) {
			w.conditions = true
			w.sync("shop", firstCommit, w.born, nil, "catalog", "orders", "checkout", "cart")
		},
		play: func(p *detectionPlay) {
			p.w.sync("shop", secondCommit, p.broke, nil, "catalog", "orders", "checkout", "cart")
			p.w.app("catalog").newPod = neverPulls
			p.w.app("orders").slower = steps(p.broke.Add(time.Minute), 1, 8)
			p.goneAfter(35 * time.Minute)
		},
	},
	{
		name:   "库没慢，一个服务每个请求多查了二十次",
		world:  func(w *sceneWorld) { ordersDB(w, map[string]float64{"cart": 2, "catalog": 1}) },
		causes: []claimCause{{hit: []string{"cart"}}},
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").more = during(p.broke, 30*time.Minute, 1, 20)
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name:   "库没慢，只有一个调用方，它自己的查询慢了",
		world:  func(w *sceneWorld) { ordersDB(w, map[string]float64{"cart": 2}) },
		causes: []claimCause{{hit: []string{"cart"}, source: "mysql:orders"}}, // 只看得到它一个：可以写成库，但要写明只看得到这一个调用方
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").own = during(p.broke, 30*time.Minute, 1, 40)
			p.goneAfter(30 * time.Minute)
		},
		check: func(p *detectionPlay, s oneCauseSeen) []string {
			if !strings.Contains(fmt.Sprint(s.told), "只看得到") && !strings.Contains(fmt.Sprint(s.told), "也可能") {
				return []string{"没写明只看得到这一个调用方"}
			}
			return nil
		},
	},
	{
		name:   "等连接池：看着像库慢，库其实照旧",
		world:  func(w *sceneWorld) { ordersDB(w, map[string]float64{"cart": 2, "catalog": 1}) },
		causes: []claimCause{{hit: []string{"cart"}}},
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").pool = during(p.broke, 30*time.Minute, 0, 400)
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name:   "库报错，用它的四个里两个又互相调用",
		causes: []claimCause{{hit: []string{"checkout", "orders", "cart", "billing"}, source: "mysql:orders"}},
		world: func(w *sceneWorld) {
			edgeWorld(1)(w)
			w.app("billing").rps = 3
			ordersDB(w, map[string]float64{"checkout": 1, "orders": 2, "cart": 1, "billing": 1})
		},
		play: func(p *detectionPlay) {
			p.dependencyOn("cart").on.fails = during(p.broke, 30*time.Minute, 0, 0.5)
			p.goneAfter(30 * time.Minute)
		},
	},
}
