package atlhyper_master_v2

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 监控自己看不见了、时钟不对、链路晚到；证书、用户自己写的条件、两个集群里同名的服务

// stationGone Station 停了这么久：快照、心跳、指令都没有，这一段的链路也没人收
func (p *detectionPlay) stationGone(d time.Duration) {
	p.w.setGap(false, true)
	p.agentGone(d)
	p.w.setGap(false, false)
}

func (w *sceneWorld) lateRandom() { w.lateRng = rand.New(rand.NewPCG(w.seed, 18)) }

// saysAfter 之后有没有一条写着这几个字里的一个
func saysAfter(s oneCauseSeen, at time.Time, words ...string) bool {
	for _, l := range s.told {
		for _, word := range words {
			if l.at.After(at) && strings.Contains(fmt.Sprint(l.detail), word) {
				return true
			}
		}
	}
	return false
}

// recoveredWhile 坏着的时候写成了已恢复
func recoveredWhile(name string, from, to time.Duration) func(p *detectionPlay, s oneCauseSeen) []string {
	return func(p *detectionPlay, s oneCauseSeen) []string {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, l := range p.lines {
			if after := l.at.Sub(p.broke); l.what == "transition recovery_started" && nameOf(l.subject) == name && after > from && after < to {
				return []string{fmt.Sprintf("%s 还坏着，%s 写成已恢复", name, spanText(after))}
			}
		}
		return nil
	}
}

var blindCases = []claimCase{
	{
		name: "一台节点的 Agent 没了两个小时，应用都好着", calm: true,
		play: func(p *detectionPlay) {
			p.w.node("node-2").blind = true
			p.steady(2 * time.Hour)
			p.w.node("node-2").blind = false
			p.live(20 * time.Minute)
		},
		check: func(p *detectionPlay, s oneCauseSeen) []string {
			if !saysAfter(s, p.broke, "node-2") {
				return []string{"这台的读数与日志断了两小时，没说"}
			}
			return nil
		},
	},
	{
		name: "节点磁盘快满了，那台的 Agent 随后也没了",
		play: func(p *detectionPlay) {
			p.w.node("node-2").disk = 96
			p.live(20 * time.Minute)
			p.w.node("node-2").blind = true
			p.live(time.Hour)
		},
		check: recoveredWhile("node-2", 20*time.Minute, 80*time.Minute),
	},
	{
		name: "Station 重启四十秒，应用都好着", calm: true, most: 0,
		play: func(p *detectionPlay) { p.stationGone(40 * time.Second); p.live(45 * time.Minute) },
	},
	{
		name: "Station 停了八分钟，应用都好着", calm: true, most: 2,
		play: func(p *detectionPlay) { p.stationGone(8 * time.Minute); p.live(45 * time.Minute) },
	},
	{
		name: "一个服务正在报错，Station 重启五分钟，回来还在报错", most: 5,
		causes: []claimCause{{hit: []string{"catalog"}}},
		play: func(p *detectionPlay) {
			p.w.app("catalog").fails = during(p.broke, time.Hour, 0.002, 0.3)
			p.live(15 * time.Minute)
			p.stationGone(5 * time.Minute)
			p.goneAfter(40 * time.Minute)
		},
		check: recoveredWhile("catalog", 5*time.Minute, time.Hour),
	},
	{
		name: "一个服务正在报错，库写不进去四十分钟，之后补齐，一直没好", most: 5,
		causes: []claimCause{{hit: []string{"catalog"}}},
		play: func(p *detectionPlay) {
			p.w.app("catalog").fails = during(p.broke, 80*time.Minute, 0.002, 0.3)
			p.live(15 * time.Minute)
			p.w.writeStops()
			p.live(40 * time.Minute)
			p.w.writeResumes()
			p.goneAfter(25 * time.Minute)
		},
		check: recoveredWhile("catalog", 5*time.Minute, 80*time.Minute),
	},
	{
		name:   "库写不进去的四十分钟里，一个服务坏了二十五分钟又好了",
		causes: []claimCause{{hit: []string{"catalog"}, unseen: true}},
		world:  func(w *sceneWorld) { w.archive = map[string][]archivedSlot{} },
		play: func(p *detectionPlay) {
			p.w.writeStops()
			p.w.app("catalog").fails = during(p.broke.Add(5*time.Minute), 25*time.Minute, 0.002, 0.4)
			p.live(40 * time.Minute)
			p.w.writeResumes()
			p.live(45 * time.Minute)
		},
	},
	{
		name: "采集器丢了六成，二十五分钟，应用都好着", calm: true, most: 2,
		play: func(p *detectionPlay) {
			p.w.sampled = during(p.broke, 25*time.Minute, 1, 0.4)
			p.live(80 * time.Minute)
		},
	},
	{
		name: "一台节点的时钟慢四分钟，上面一个单副本的服务，什么都没坏", calm: true, most: 1,
		world: func(w *sceneWorld) { w.addCoupon(4); w.lateRandom(); w.node("node-3").skew = -4 * time.Minute },
		play:  func(p *detectionPlay) { p.live(2 * time.Hour) },
	},
	{
		name: "一台节点的时钟慢四分钟，一个服务五个副本里四个在上面，什么都没坏", calm: true, most: 1,
		world: func(w *sceneWorld) {
			w.lateRandom()
			w.node("node-3").skew = -4 * time.Minute
			a := w.add(&sceneApp{ns: "shop", name: "search", want: 5, rps: 8, swing: 0.5, medianMs: 30})
			for i, pod := range a.pods {
				pod.node = []string{"node-3", "node-1", "node-3", "node-3", "node-3"}[i]
			}
		},
		play: func(p *detectionPlay) { p.live(2 * time.Hour) },
	},
	{
		name: "一台节点的时钟走着走着慢了三分钟，什么都没坏", calm: true, most: 1,
		world: func(w *sceneWorld) { w.addCoupon(4); w.lateRandom() },
		play: func(p *detectionPlay) {
			p.w.node("node-3").skew = -3 * time.Minute
			p.live(2 * time.Hour)
		},
	},
	{
		name: "一台节点的时钟快四分钟，上面一个单副本的服务，什么都没坏", calm: true, most: 1,
		world: func(w *sceneWorld) { w.addCoupon(4); w.lateRandom(); w.node("node-3").skew = 4 * time.Minute },
		play:  func(p *detectionPlay) { p.steady(2 * time.Hour) },
	},
	{
		name:   "链路晚二十五秒才查得到，一个服务报错二十分钟",
		world:  func(w *sceneWorld) { w.lateRandom(); w.lateBy = 25 * time.Second },
		causes: []claimCause{{hit: []string{"catalog"}}}, most: 3,
		play: func(p *detectionPlay) {
			p.w.app("catalog").fails = during(p.broke, 20*time.Minute, 0.002, 0.3)
			p.goneAfter(20 * time.Minute)
		},
	},
}

// condition 用户自己写一条告警条件
func (p *detectionPlay) condition(name, metric string, target model.ConditionTarget, over float64, lasts time.Duration) {
	seconds, on := int(lasts.Seconds()), true
	source := model.ConditionSourceMetric
	if strings.HasPrefix(metric, "probe.") {
		source = model.ConditionSourceProbe
	}
	_, err := p.conditions.Create(context.Background(), model.ConditionInput{ClusterID: p.c.id, Name: name, Source: source, Target: target, Metric: metric, Op: "gt", Threshold: &over, ForSeconds: &seconds, Severity: "high", Enabled: &on}, "alice")
	p.must(err)
}

var besideCases = []claimCase{
	{
		name: "证书七天内到期，两小时后续了", most: 2,
		world: func(w *sceneWorld) {
			w.certs = map[string]time.Time{"cart.example.com": w.opened.Add(7*24*time.Hour + 30*time.Minute + shortUsual)}
		},
		play: func(p *detectionPlay) {
			p.live(3 * time.Hour)
			p.w.certs = map[string]time.Time{"cart.example.com": time.Now().Add(90 * 24 * time.Hour)}
			p.healed = time.Now()
			p.live(time.Hour)
		},
		check: func(p *detectionPlay, s oneCauseSeen) (wrong []string) {
			if !saysAfter(s, p.broke, "证书") {
				wrong = append(wrong, "快到期了没说")
			}
			if !saysAfter(s, p.healed, "证书") {
				wrong = append(wrong, "续好了没说")
			}
			return wrong
		},
	},
	{
		name: "证书到期没人续，网址打不开了", most: 3,
		world: func(w *sceneWorld) {
			w.certs = map[string]time.Time{"cart.example.com": w.opened.Add(shortUsual + 90*time.Minute)}
		},
		play: func(p *detectionPlay) { p.broke = p.broke.Add(-30 * time.Minute); p.live(3 * time.Hour) },
		check: func(p *detectionPlay, s oneCauseSeen) (wrong []string) {
			for _, l := range s.told {
				if text := fmt.Sprint(l.detail); strings.Contains(text, "打不开") && !strings.Contains(text, "证书") {
					wrong = append(wrong, "打不开的那一条没写是证书过期")
				}
			}
			if !saysAfter(s, p.broke, "打不开") {
				wrong = append(wrong, "网址打不开了没说")
			}
			return wrong
		},
	},
	{
		name: "证书还剩五天，网址因为别的事打不开了四十分钟", most: 3,
		world: func(w *sceneWorld) {
			w.certs = map[string]time.Time{"cart.example.com": w.opened.Add(5 * 24 * time.Hour)}
		},
		play: func(p *detectionPlay) {
			p.w.cutOff = during(p.broke, 40*time.Minute, 0, 1)
			p.goneAfter(40 * time.Minute)
		},
		check: func(p *detectionPlay, s oneCauseSeen) (wrong []string) {
			for _, l := range s.told {
				if strings.Contains(fmt.Sprint(l.detail), "cart.example.com") && strings.Contains(fmt.Sprint(l.detail), "打不开") {
					return nil
				}
			}
			return []string{"cart.example.com 打不开了四十分钟，没说"}
		},
	},
	{
		name: "入口先有一点点错，没到要说的程度；半小时后从外面彻底打不开", most: 3,
		play: func(p *detectionPlay) {
			p.w.app("cart").fails = during(p.broke, 70*time.Minute, 0.002, 0.04)
			p.live(30 * time.Minute)
			p.w.cutOff = during(time.Now(), 40*time.Minute, 0, 1)
			p.goneAfter(40 * time.Minute)
		},
		check: func(p *detectionPlay, s oneCauseSeen) []string {
			for _, l := range s.told {
				if text := fmt.Sprint(l.detail); strings.Contains(text, "cart.example.com") && strings.Contains(text, "打不开") {
					return nil
				}
			}
			return []string{"cart.example.com 打不开了四十分钟，没说"}
		},
	},
	{
		name: "用户写了「错误率超过 5%」，与自带检测同时响", most: 4,
		causes: []claimCause{{hit: []string{"catalog"}}},
		play: func(p *detectionPlay) {
			p.condition("商品服务出错", "service.error_rate", model.ConditionTarget{Kind: "service", Namespace: "shop", Name: "catalog"}, 5, 5*time.Minute)
			p.w.app("catalog").fails = during(p.broke, 30*time.Minute, 0.002, 0.3)
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name: "用户写了「连续打不开超过 2 次」，与自带检测同时响", most: 3,
		causes: []claimCause{{hit: []string{"cart"}}},
		play: func(p *detectionPlay) {
			p.condition("购物车打不开", "probe.consecutive_failures", model.ConditionTarget{Kind: "host", Name: "cart.example.com"}, 2, 0)
			p.drops("cart", p.broke, 30*time.Minute)
			p.goneAfter(30 * time.Minute)
		},
	},
	{
		name: "用户写了「内存超过 60%」，一直就在六成上下", most: 2,
		play: func(p *detectionPlay) {
			p.condition("内存高", "pod.memory_limit_pct", model.ConditionTarget{Kind: "pod", Namespace: "shop", Name: "catalog"}, 60, 0)
			p.w.app("catalog").usage = func(now time.Time) float64 { return 512 * (0.6 + 0.02*float64(now.Minute()%12-6)/6) }
			p.live(3 * time.Hour)
		},
	},
	{
		name: "两个集群里都有 shop/catalog：东边的报错，西边的没就绪", most: 4,
		world: func(w *sceneWorld) { w.twin = newSceneWorld(w.seed + 1) },
		play: func(p *detectionPlay) {
			p.w.app("catalog").fails = during(p.broke, 30*time.Minute, 0.002, 0.3)
			west := p.w.twin.app("catalog")
			for _, pod := range west.pods {
				pod.life = notReadyFor(p.broke.Add(time.Minute), 28*time.Minute, pod.life)
			}
			p.goneAfter(30 * time.Minute)
		},
		check: func(p *detectionPlay, s oneCauseSeen) (wrong []string) {
			for _, l := range s.told {
				text := fmt.Sprint(l.detail)
				for _, item := range strings.Split(text, "\n• ") {
					first, _, _ := strings.Cut(item, "\n")
					if strings.Contains(first, "catalog") && !strings.Contains(text, "[east]") && !strings.Contains(text, "[west]") && !strings.Contains(item, "east") && !strings.Contains(item, "west") {
						wrong = append(wrong, "没写是哪个集群的："+first)
					}
				}
			}
			if !saysAfter(s, p.broke, "[east]", "east") || !saysAfter(s, p.broke, "[west]", "west") {
				wrong = append(wrong, "有一边的没说")
			}
			return wrong
		},
	},
}
