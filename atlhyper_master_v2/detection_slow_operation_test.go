package atlhyper_master_v2

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 一个平时就慢的接口只占百分之几的请求：它再慢几倍，整个服务的 P95 也看不出来，要拿它和自己平时比

// loginApp 登录平时占 share、中位数 ms 毫秒，其余的同 mixedApp
func loginApp(share, ms float64) func(w *sceneWorld) {
	return func(w *sceneWorld) {
		a := mixedApp(w)
		a.ops[3].share, a.ops[3].medianMs, a.ops[0].share = share, ms, 0.62-share
	}
}

func loginScene(name, group string, share, ms float64, want detectionAnswer, changes ...func(p *detectionPlay)) detectionScenario {
	s := mixScene(name, group, want, changes...)
	s.world = loginApp(share, ms)
	return s
}

// slowerThanItself 满二十分钟才算，说的时候半小时上下；最多说一次、好了再一次
var slowerThanItself = detectionAnswer{on: onApp("shop", "cart"), also: []string{"shop/ingress/cart"}, within: 30 * time.Minute, tell: true, toldWithin: 40 * time.Minute, notices: 2, recovers: true}

// barelySlower 只慢到两倍半的，慢请求要攒一阵才看得出来
var barelySlower = slowerThanItself.changed(func(a *detectionAnswer) { a.within, a.toldWithin = 40*time.Minute, 50*time.Minute })

// changed 同一个答案改几样
func (a detectionAnswer) changed(change func(a *detectionAnswer)) detectionAnswer {
	change(&a)
	return a
}

var slowOperationScenes = []detectionScenario{
	loginScene("占百分之四的登录平时就慢，慢到四倍", groupFault, 0.04, 900, slowerThanItself, opOf(opSlow, 1, 4)),
	loginScene("占百分之二的登录平时就慢，慢到两倍半", groupFault, 0.02, 900, barelySlower, opOf(opSlow, 1, 2.5)),
	loginScene("占百分之四的登录来的多到三倍，也慢到两倍半", groupFault, 0.04, 900, barelySlower, opOf(opSlow, 3, 2.5)),
	loginScene("占百分之二的登录平时要六秒，慢到两倍半", groupFault, 0.02, 6000, barelySlower, opOf(opSlow, 1, 2.5)),
	loginScene("占百分之四的登录平时要六秒，慢到八倍", groupFault, 0.04, 6000, slowerThanItself, opOf(opSlow, 1, 8)), // P99 那条固定的线也看得见它，只是在线上下晃：不许好了又坏来回说
	{
		name: "登录慢到四倍，说了之后主控重启", group: groupFault, usual: shortUsual, world: loginApp(0.04, 900), want: slowerThanItself,
		play: func(p *detectionPlay) {
			opOf(opSlow, 1, 4)(p)
			p.live(45 * time.Minute)
			p.masterDown(time.Minute)
			p.steady(75 * time.Minute)
			p.heal()
			p.w.app("cart").ops[3].slower = nil
			p.steady(75 * time.Minute)
		},
	},
	{
		name: "登录先慢到四倍，一小时后整个服务都慢了", group: groupFault, usual: shortUsual, world: loginApp(0.04, 900), want: slowerThanItself,
		play: func(p *detectionPlay) {
			opOf(opSlow, 1, 4)(p)
			p.live(time.Hour)
			p.w.app("cart").slower = steps(time.Now(), 1, 4)
			p.live(time.Hour)
			p.heal()
			p.w.app("cart").ops[3].slower = nil
			p.steady(75 * time.Minute)
		},
	},
	{
		name: "登录刚慢了几分钟，存储断了半小时", group: groupDataGap, usual: shortUsual, world: loginApp(0.04, 900), // 断的这一阵说明不了什么：回来之后重新等满。断了与回来各一条
		want: slowerThanItself.changed(func(a *detectionAnswer) { a.within, a.toldWithin, a.notices = 65*time.Minute, 75*time.Minute, 4 }),
		play: func(p *detectionPlay) {
			opOf(opSlow, 1, 4)(p)
			p.live(8 * time.Minute)
			p.storeGone(30*time.Minute, false)
			p.steady(80 * time.Minute)
			p.heal()
			p.w.app("cart").ops[3].slower = nil
			p.steady(75 * time.Minute)
		},
	},
	loginScene("平时就慢的登录只慢到一点六倍", groupNormal, 0.04, 900, detectionAnswer{}, opOf(opSlow, 1, 1.6)),
	loginScene("平时就慢的登录来的多到三倍，没变慢", groupNormal, 0.04, 900, detectionAnswer{}, opOf(opSlow, 3, 1)),
	loginScene("一刻钟才二十几个请求的登录慢到四倍", groupNormal, 0.003, 900, detectionAnswer{}, opOf(opSlow, 1, 4)),
	{
		name: "以前没有过的慢接口，占百分之一点五", group: groupNormal, usual: shortUsual,
		world: func(w *sceneWorld) {
			a := mixedApp(w)
			a.ops = append(a.ops, sceneOp{name: opNever, share: 1e-9, medianMs: 900, spread: 0.35})
		},
		play: func(p *detectionPlay) {
			opOf(opNever, 0.015/1e-9, 1)(p)
			p.live(2 * time.Hour)
		},
	},
	{
		name: "发布之后缓存还空着，登录慢了三倍，一刻钟就好", group: groupNormal, usual: shortUsual, world: loginApp(0.04, 900),
		play: func(p *detectionPlay) {
			p.w.app("cart").release(p.broke, nil)
			p.w.app("cart").ops[3].slower = during(p.broke, 15*time.Minute, 1, 3)
			p.live(time.Hour)
			p.steady(time.Hour)
		},
	},
	{
		name: "登录每天这个时候都慢三倍，四十分钟", group: groupNormal, usual: shortUsual,
		world: func(w *sceneWorld) {
			loginApp(0.04, 900)(w)
			w.app("cart").ops[3].slower = func(now time.Time) float64 {
				if at := now.UTC(); at.Hour() == 10 && at.Minute() >= 10 && at.Minute() < 50 {
					return 3
				}
				return 1
			}
		},
		play: func(p *detectionPlay) { p.live(2 * time.Hour) },
	},
}

// 通知里写得清是哪个接口、占请求的百分之几、现在与平时多少；一起事件里先说接口、后来换成说整个服务
func TestSlowOperation_ToldWhichOne(t *testing.T) {
	if withoutRace.Rerun(t, "TestSlowOperation_ToldWhichOne") {
		return
	}
	scene := func(name string) detectionScenario {
		for _, sc := range slowOperationScenes {
			if sc.name == name {
				return sc
			}
		}
		t.Fatalf("没有「%s」", name)
		return detectionScenario{}
	}
	out := playDetection(t, scene("占百分之四的登录平时就慢，慢到四倍"))
	if len(out.told) != 2 || len(out.incidents) != 1 {
		t.Fatalf("开了 %d 起、说了 %d 条：%+v", len(out.incidents), len(out.told), out.told)
	}
	text := out.told[0].detail.(string)
	for _, part := range []string{"接口 POST /login（占请求的 4%）的 P95 6.", "平时最多 1.", "整个服务的 P95 看不出变慢"} {
		if !strings.Contains(text, part) {
			t.Errorf("没写「%s」：%s", part, text)
		}
	}

	// 一小时后整个服务都慢了：还是那一起、中间没好过，事件里改说整个服务
	sc := scene("登录先慢到四倍，一小时后整个服务都慢了")
	var one, whole *aiops.IncidentWhat
	sc.play = func(p *detectionPlay) {
		opOf(opSlow, 1, 4)(p)
		p.live(time.Hour)
		one = p.openOne(t, "shop/service/cart@prod").What
		p.w.app("cart").slower = steps(time.Now(), 1, 4)
		p.live(time.Hour)
		whole = p.openOne(t, "shop/service/cart@prod").What
	}
	out = playDetection(t, sc)
	if one == nil || !one.OnlyOperation || one.Operation == nil || one.Operation.Name != opSlow || *one.Number.Now < 5000 {
		t.Errorf("先是登录慢：%+v", one)
	}
	if whole == nil || whole.OnlyOperation || *whole.Number.Now > 5000 {
		t.Errorf("后来是整个服务慢：%+v", whole)
	}
	for _, inc := range out.incidents {
		if plainSubject(inc.subject) == "shop/service/cart" && (inc.id != out.incidents[0].id || inc.recurred > 0 || len(inc.recovered) > 0) {
			t.Errorf("该是同一起、中间没好过：%s", describeIncident(inc, out))
		}
	}
}
