package sustained

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

const (
	opItems, opSearch, opLogin = "GET /items", "GET /search", "POST /login"
	// calmFirst 先放这么久平时再出事
	calmFirst = 30 * time.Minute
)

// shopWithLogin 每秒八个请求：登录平时就慢（中位数 0.9 秒、P95 1.6 秒）、占 share，其余三四十毫秒
func shopWithLogin(share float64) *simShop {
	return newShop("cart", 7,
		&simOperation{name: opItems, rate: 8 * (0.94 - share), median: 35, sigma: 0.5},
		&simOperation{name: opSearch, rate: 8 * 0.06, median: 50, sigma: 0.5},
		&simOperation{name: opLogin, rate: 8 * share, median: 900, sigma: 0.35})
}

func (s *simShop) op(name string) *simOperation {
	for _, op := range s.ops {
		if op.name == name {
			return op
		}
	}
	return nil
}

// said 报过的几段写成一行，看着红的时候用
func said(spans []toldSpan) string {
	var parts []string
	for _, s := range spans {
		parts = append(parts, fmt.Sprintf("%s「%s」%s–%s", s.service, s.operation, s.from, s.to))
	}
	return strings.Join(parts, "；")
}

// 一个接口比自己平时慢了几倍，整个服务的 P95 看不出来：满二十分钟说，写明是哪个接口；好了十来分钟之内不再说，也不再说回来
func TestSlowOperation_AgainstItself(t *testing.T) {
	if withoutRace.Rerun(t, "TestSlowOperation_AgainstItself") {
		return
	}
	for _, tc := range []struct {
		name         string
		share        float64
		slower, more float64
		operation    string        // 该说哪个接口；空 = 不该说
		within       time.Duration // 最晚多久说
	}{
		{"占百分之四，慢到四倍", 0.04, 4, 1, opLogin, 25 * time.Minute},
		{"占百分之四，慢到两倍半", 0.04, 2.5, 1, opLogin, 32 * time.Minute},
		{"占百分之二，慢到两倍半", 0.02, 2.5, 1, opLogin, 40 * time.Minute},
		{"占百分之四，来的多到三倍，也慢到两倍半", 0.04, 2.5, 3, opLogin, 32 * time.Minute},
		{"占百分之四，只慢到一点六倍", 0.04, 1.6, 1, "", 0},
		{"占百分之四，只是来的多到三倍", 0.04, 1, 3, "", 0},
		{"十五分钟里只有三十几个请求，慢到四倍", 0.005, 4, 1, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shop := shopWithLogin(tc.share)
			c := newSimCluster(t, shop)
			if early := c.play(calmFirst); len(early) > 0 {
				t.Fatalf("还没出事就说了：%s", said(early))
			}
			broke, healed := c.now, c.now.Add(90*time.Minute)
			shop.op(opLogin).slower, shop.op(opLogin).more = from(broke, tc.slower, healed), from(broke, tc.more, healed)
			spans := c.play(4 * time.Hour)
			if tc.operation == "" {
				if len(spans) > 0 {
					t.Fatalf("不该说，说了：%s", said(spans))
				}
				return
			}
			if len(spans) != 1 || spans[0].operation != tc.operation || spans[0].from < HoldFew || spans[0].from > tc.within {
				t.Fatalf("该在 %s–%s 之间说一次「%s」，说了：%s", HoldFew, tc.within, tc.operation, said(spans))
			}
			if after := spans[0].to - 90*time.Minute; after < 0 || after > 13*time.Minute {
				t.Errorf("好了之后 %s 才不再说", after)
			}
			f := spans[0].last
			first := spans[0].first
			if op := f.Usual.Operation; op == nil || !f.Usual.OnlyOperation || f.Kind != KindLatency || math.Abs(op.SharePercent-100*tc.share*tc.more) > 0.4*100*tc.share*tc.more {
				t.Errorf("该写明只有它慢、占请求的百分之几：%+v %+v", f.Usual, op)
			}
			usual := 1600.0
			if got := *first.Usual.SameTime; got < 0.9*usual || got > 1.2*usual || *first.Usual.Operation.Usual < 0.9*usual || *first.Usual.Operation.Usual > 1.2*usual {
				t.Errorf("它平时的 P95 写成 %.0f、%.0f 毫秒", got, *first.Usual.Operation.Usual)
			}
			if got := *first.Usual.Now; got < 2*usual || got != first.Usual.Operation.Now {
				t.Errorf("现在写成 %.0f、%.0f 毫秒", got, first.Usual.Operation.Now)
			}
			if start := first.Since.Sub(broke); start < -2*time.Minute || start > 8*time.Minute {
				t.Errorf("从出事之后 %s 起", start)
			}
		})
	}
}

// 没有平时可比的不说：以前没有过的接口、刚装上几个小时的
func TestSlowOperation_NothingToCompare(t *testing.T) {
	begin := simEpoch.Add(simStart + 10*time.Hour)
	for name, prepare := range map[string]func(s *simShop){
		"两小时前才有的接口": func(s *simShop) { s.op(opLogin).born = begin.Add(-2 * time.Hour) },
		"装上才五小时":    func(s *simShop) { s.since = begin.Add(-5 * time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			shop := shopWithLogin(0.04)
			prepare(shop)
			c := newSimCluster(t, shop)
			c.play(calmFirst)
			shop.op(opLogin).slower = from(c.now, 4, time.Time{})
			if spans := c.play(2 * time.Hour); len(spans) > 0 {
				t.Errorf("说了：%s", said(spans))
			}
		})
	}
}

// 前几天只存着两天的：照样比得了，不因为别的几天没有就一直读不完
func TestSlowOperation_OnlyTwoDaysKept(t *testing.T) {
	shop := shopWithLogin(0.04)
	c := newSimCluster(t, shop)
	c.kept = c.now.Truncate(time.Hour).Add(-50 * time.Hour)
	c.play(calmFirst)
	shop.op(opLogin).slower = from(c.now, 4, time.Time{})
	spans := c.play(2 * time.Hour)
	if len(spans) != 1 || spans[0].from > 25*time.Minute || spans[0].to < 2*time.Hour-simSlot || spans[0].last.Held {
		t.Errorf("说了：%s", said(spans))
	}
}

// 整个服务都慢了：说整个服务，不另说哪个接口；先是一个接口慢、后来整个服务也慢了，换成说整个服务
func TestSlowOperation_WholeServiceFirst(t *testing.T) {
	shop := shopWithLogin(0.04)
	c := newSimCluster(t, shop)
	c.play(calmFirst)
	broke := c.now
	for _, op := range shop.ops {
		op.slower = from(broke, 3, broke.Add(2*time.Hour))
	}
	if spans := c.play(4 * time.Hour); len(spans) != 1 || spans[0].operation != "" || spans[0].from > 15*time.Minute {
		t.Errorf("一起慢的：%s", said(spans))
	}

	shop = shopWithLogin(0.04)
	c = newSimCluster(t, shop)
	c.play(calmFirst)
	broke = c.now
	shop.op(opLogin).slower = from(broke, 4, time.Time{})
	shop.op(opItems).slower = from(broke.Add(time.Hour), 8, time.Time{})
	spans := c.play(2 * time.Hour)
	if len(spans) != 2 || spans[0].operation != opLogin || spans[1].operation != "" || spans[1].from-spans[0].to != simSlot {
		t.Errorf("后来一起慢的：%s", said(spans))
	}
}

// 两处慢的只说一处，说拖累最多的那个
func TestSlowOperation_TheWorstOne(t *testing.T) {
	shop := newShop("cart", 9,
		&simOperation{name: opItems, rate: 8, median: 35, sigma: 0.5},
		&simOperation{name: "GET /export", rate: 0.12, median: 800, sigma: 0.35},
		&simOperation{name: opLogin, rate: 0.16, median: 900, sigma: 0.35})
	c := newSimCluster(t, shop)
	c.play(calmFirst)
	shop.op("GET /export").slower, shop.op(opLogin).slower = from(c.now, 3, time.Time{}), from(c.now, 6, time.Time{})
	var found []Finding
	for end := c.now.Add(time.Hour); c.now.Before(end); {
		if found = c.step(); len(found) > 1 {
			t.Fatalf("说了 %d 条", len(found))
		}
	}
	if len(found) != 1 || found[0].Usual.Operation.Name != opLogin {
		t.Errorf("该说登录：%+v", found)
	}
	if now := c.tracker.Current("east", keyOf("cart"), c.now); len(now) != 2 || now[0].Usual.Operation.Name != opLogin {
		t.Errorf("能认的该是两个接口，拖累多的在前：%+v", now)
	}
}

// 跨过一个整点、要读新的几个小时：没读完之前先用着上一次算的，不当成说不出平时
func TestUsualSpeed_WhileReading(t *testing.T) {
	c := newSimCluster(t, shopWithLogin(0.04))
	track, tr, op := &clusterTrack{hours: newHourStore("east", c)}, &track{key: keyOf("cart")}, &slowOperation{name: opLogin}
	rounds := 0
	for u := (*usual)(nil); u == nil; rounds++ {
		track.hours.operations.nextRound(c.now)
		if u = track.usualSpeed(tr, op, nil, c.now); rounds > 5 {
			t.Fatal("读了五份快照还没读完")
		}
		if track.hours.operations.left != operationHoursPerRound {
			t.Fatal("占了整个服务那边的份额")
		}
	}
	if rounds < 3 {
		t.Errorf("二十来个小时 %d 份就读完了：一份快照读得太多", rounds)
	}
	before := op.calm.usual
	c.now = c.now.Add(time.Hour)
	track.hours.operations.nextRound(c.now)
	track.hours.operations.ownLeft = 1
	if got := track.usualSpeed(tr, op, nil, c.now); got != before {
		t.Error("没读完：该先用着上一次算的")
	}
	track.hours.operations.nextRound(c.now)
	track.hours.operations.ownLeft = 24
	if got := track.usualSpeed(tr, op, nil, c.now); got == nil || got == before {
		t.Error("读完了：该换成新的")
	}
}

// 请求涨到四倍的时候跟着慢一些不算：整个服务也是这么放宽的
func TestSlowOperation_BusierThanEver(t *testing.T) {
	shop := shopWithLogin(0.04)
	c := newSimCluster(t, shop)
	c.play(calmFirst)
	for _, op := range shop.ops {
		op.more = from(c.now, 4, time.Time{})
	}
	shop.op(opLogin).slower = from(c.now, 2.6, time.Time{})
	if spans := c.play(90 * time.Minute); len(spans) > 0 {
		t.Errorf("说了：%s", said(spans))
	}
}

// 主控起来的时候就慢着、以前没说过的：窗口里那一刻钟都是慢的，也要自己看满二十分钟
func TestSlowOperation_AlreadySlowAtStart(t *testing.T) {
	shop := shopWithLogin(0.04)
	c := newSimCluster(t, shop)
	c.play(calmFirst)
	shop.op(opLogin).slower = from(c.now, 4, time.Time{})
	c.play(18 * time.Minute)
	c.tracker = NewTracker(c)
	began := c.now
	spans := c.play(time.Hour)
	if len(spans) != 1 || spans[0].from < HoldFew {
		t.Fatalf("说了：%s", said(spans))
	}
	if before := began.Sub(spans[0].first.Since); before < 6*time.Minute || before > 15*time.Minute {
		t.Errorf("该说从起来之前就慢着：早 %s", before)
	}
}

// 平时有百分之四点四没命中缓存、慢十几倍，P95 刚好卡在快的那一头；多到百分之七，P95 一下跳高好几倍，其实只多了一点点：不说。多到一成多才说，说了就一直说着
func TestSlowOperation_OnTheEdge(t *testing.T) {
	if withoutRace.Rerun(t, "TestSlowOperation_OnTheEdge") {
		return
	}
	for _, tc := range []struct {
		rare float64
		told bool
	}{{0.07, false}, {0.12, true}, {0.2, true}} {
		shop := shopWithLogin(0.04)
		login := shop.op(opLogin)
		login.rate, login.median, login.sigma = 1, 100, 0.2
		c := newSimCluster(t, shop)
		login.rare = func(time.Time) float64 { return 0.044 }
		c.play(calmFirst)
		broke := c.now
		login.rare = func(at time.Time) float64 {
			if at.Before(broke) {
				return 0.044
			}
			return tc.rare
		}
		if spans := c.play(3 * time.Hour); len(spans) > 1 || len(spans) > 0 != tc.told || tc.told && (spans[0].operation != opLogin || spans[0].to < 3*time.Hour-simSlot) {
			t.Errorf("没命中的占 %.0f%%：%s", 100*tc.rare, said(spans))
		}
	}
}

// 最近五分钟的平均要回到平时附近，而且不是碰巧：忽快忽慢、请求又少的，看不出来就等整个窗口
func TestBackTo(t *testing.T) {
	at := simEpoch
	steady := func(n, mean float64) (r ring) {
		for i := range 40 {
			r.push(reading{at: at.Add(time.Duration(i) * simSlot), n: n, meanMs: mean, latest: int64(i)})
		}
		return r
	}
	for _, c := range []struct {
		name                  string
		n, mean, p99, slowest float64 // 现在一刻钟几个、平均多少；平时的 P99（平均都是 100 毫秒）；这一次最慢的时候平均多少
		back                  bool
	}{
		{"回来了", 300, 110, 180, 800, true},
		{"从八倍好到还慢着八成", 300, 180, 180, 800, false},
		{"最慢的时候平均也只多四成，还是那样", 3000, 138, 180, 140, false},
		{"最慢的时候平均也只多四成，回来了", 3000, 105, 180, 140, true},
		{"请求少、快慢差得多：说不准", 60, 110, 400, 800, false},
		{"请求多、快慢差得多", 6000, 110, 400, 800, true},
		{"五分钟不到十个", 24, 100, 120, 800, false},
	} {
		usual := &hourOf{stats: apm.RequestStats{Count: 1000, SumNs: 1000 * 100e6}, p95: 120, p99: c.p99}
		if got := steady(c.n, c.mean).backTo(usual, c.slowest); got != c.back {
			t.Errorf("%s：得 %v", c.name, got)
		}
	}
}

// 说过的接口后来看出是被调用的带的：不收回（收掉会写成已恢复）；没说过的不说
func TestSlowOperation_ToldIsNotTakenBack(t *testing.T) {
	now := simEpoch.Add(simStart)
	e := &episode{since: now.Add(-time.Hour), confirmed: true, told: true, last: verdict{ok: true, extra: 10}}
	cart := &track{key: keyOf("cart"), entity: keyOf("cart"), slow: map[string]*slowOperation{opLogin: {name: opLogin, episode: e}}}
	users := &track{key: keyOf("users"), entity: keyOf("users")}
	users.kinds[KindLatency] = &episode{since: now.Add(-time.Hour), last: verdict{ok: true, extra: 50}}
	c := &clusterTrack{tracks: map[string]*track{cart.key: cart, users.key: users}}
	r := Round{At: now, Around: quietAround()}
	r.Around.Calls = []Call{{From: cart.entity, To: users.entity, PerRequest: 1}}
	if c.explain(r); e.explained {
		t.Error("说过的收回了")
	}
	e.told = false
	if c.explain(r); !e.explained {
		t.Error("没说过的该说被调用的")
	}
}

// 在两倍上下晃：说过了就一直说着，不来回跳
func TestSlowOperation_AroundTheLine(t *testing.T) {
	shop := shopWithLogin(0.04)
	c := newSimCluster(t, shop)
	c.play(calmFirst)
	broke := c.now
	shop.op(opLogin).slower = func(at time.Time) float64 {
		switch {
		case at.Before(broke):
			return 1
		case at.Sub(broke) < 40*time.Minute:
			return 3
		case int(at.Sub(broke)/(12*time.Minute))%2 == 0:
			return 2.3
		}
		return 1.75
	}
	if spans := c.play(4 * time.Hour); len(spans) != 1 || spans[0].to < 4*time.Hour-simSlot {
		t.Errorf("该一直说着：%s", said(spans))
	}
}

// 存储断了四十分钟：断之前刚慢了几分钟的，回来之后重新等满；断的时候已经在说的照旧
func TestSlowOperation_StorageGap(t *testing.T) {
	shop := shopWithLogin(0.04)
	c := newSimCluster(t, shop)
	c.play(calmFirst)
	shop.op(opLogin).slower = from(c.now, 4, time.Time{})
	if spans := c.play(10 * time.Minute); len(spans) > 0 {
		t.Fatalf("说早了：%s", said(spans))
	}
	c.stale = true
	c.play(40 * time.Minute)
	c.stale = false
	spans := c.play(time.Hour)
	if len(spans) != 1 || spans[0].from < HoldFew {
		t.Fatalf("回来之后要重新等满：%s", said(spans))
	}
	c.stale = true
	if spans = c.play(40 * time.Minute); len(spans) != 1 || !spans[0].last.Held {
		t.Fatalf("断着的时候照旧、没有新证据：%s", said(spans))
	}
	c.stale = false
	if spans = c.play(20 * time.Minute); len(spans) != 1 || spans[0].from > simSlot {
		t.Errorf("回来之后接着说：%s", said(spans))
	}
}

// 各接口的那一路查不了、Agent 沿用着上一份：不拿几分钟前的数一直数下去；查得了之后接着看
func TestSlowOperation_OperationsNotRefreshed(t *testing.T) {
	shop := shopWithLogin(0.04)
	c := newSimCluster(t, shop)
	c.play(calmFirst)
	shop.op(opLogin).slower = from(c.now, 4, c.now.Add(8*time.Minute))
	c.play(8 * time.Minute)
	c.frozen = true
	if spans := c.play(time.Hour); len(spans) > 0 {
		t.Errorf("八分钟就好了，拿着旧数说了：%s", said(spans))
	}
}

// 主控重启：说过只有这个接口慢的照旧接着说，和出事之前的平时比；好了照样不再说
func TestSlowOperation_AfterRestart(t *testing.T) {
	shop := shopWithLogin(0.04)
	c := newSimCluster(t, shop)
	c.play(calmFirst)
	broke := c.now
	shop.op(opLogin).slower = from(broke, 4, broke.Add(5*time.Hour))
	spans := c.play(4 * time.Hour)
	if len(spans) != 1 {
		t.Fatalf("重启之前：%s", said(spans))
	}
	last := spans[0].last
	c.tracker = NewTracker(c)
	c.tracker.Resume("east", last.Entity, last.Kind.Metric(), &last.Usual, last.Since)
	spans = c.play(3 * time.Hour)
	if len(spans) != 1 || spans[0].operation != opLogin || spans[0].from > simSlot || !spans[0].last.Since.Equal(last.Since) {
		t.Fatalf("重启之后：%s", said(spans))
	}
	if spans[0].to < time.Hour || spans[0].to > time.Hour+13*time.Minute {
		t.Errorf("好了之后 %s 才不再说", spans[0].to-time.Hour)
	}
}

// 就当新的平时：认下那个接口现在的快慢，不再说；比认下的又慢一倍才另说；撤回接着说；自己回到原来的就不算数了
func TestSlowOperation_AcceptedAsUsual(t *testing.T) {
	if withoutRace.Rerun(t, "TestSlowOperation_AcceptedAsUsual") {
		return
	}
	start := func(t *testing.T) (*simCluster, *simShop, aiops.NewUsual) {
		t.Helper()
		shop := shopWithLogin(0.04)
		c := newSimCluster(t, shop)
		c.play(calmFirst)
		shop.op(opLogin).slower = from(c.now, 4, time.Time{})
		c.play(time.Hour)
		now := c.tracker.Current("east", keyOf("cart"), c.now)
		if len(now) != 1 || !now[0].Usual.OnlyOperation {
			t.Fatalf("现在在变差的：%+v", now)
		}
		return c, shop, aiops.NewUsual{ID: 3, ClusterID: "east", ServiceKey: now[0].Service, EntityKey: now[0].Entity, Metric: now[0].Kind.Metric(), Numbers: now[0].Usual, P99Ms: now[0].P99Ms, AcceptedAt: c.now}
	}
	t.Run("不再说，又慢一倍才说", func(t *testing.T) {
		c, shop, row := start(t)
		c.tracker.Accept([]aiops.NewUsual{row})
		if spans := c.play(2 * time.Hour); len(spans) > 0 {
			t.Fatalf("认下了还说：%s", said(spans))
		}
		shop.op(opLogin).slower = from(c.now, 12, time.Time{})
		spans := c.play(time.Hour)
		if len(spans) != 1 || spans[0].operation != opLogin || spans[0].first.Usual.Accepted == nil {
			t.Fatalf("比认下的又慢三倍：%s", said(spans))
		}
	})
	t.Run("撤回接着说", func(t *testing.T) {
		c, _, row := start(t)
		c.tracker.Accept([]aiops.NewUsual{row})
		c.play(30 * time.Minute)
		if c.tracker.BuiltOn("east", []int64{3}) {
			t.Error("上面没有再认过一层")
		}
		c.tracker.Undo("east", []int64{3})
		if spans := c.play(10 * time.Minute); len(spans) != 1 || spans[0].from > simSlot {
			t.Errorf("撤回之后：%s", said(spans))
		}
	})
	t.Run("自己回到原来", func(t *testing.T) {
		c, shop, row := start(t)
		c.tracker.Accept([]aiops.NewUsual{row})
		shop.op(opLogin).slower = nil
		if spans := c.play(90 * time.Minute); len(spans) > 0 {
			t.Errorf("好了还说：%s", said(spans))
		}
		if ended := c.tracker.TakeEnded("east"); len(ended) != 1 || ended[0].ID != 3 || ended[0].Reason != aiops.NewUsualReturned {
			t.Errorf("认下的该不算数了：%+v", ended)
		}
	})
	t.Run("满七天到期", func(t *testing.T) {
		c, _, row := start(t)
		row.AcceptedAt = c.now.Add(-aiops.NewUsualLasts + time.Minute)
		c.tracker.Accept([]aiops.NewUsual{row})
		c.play(5 * time.Minute)
		if ended := c.tracker.TakeEnded("east"); len(ended) != 1 || ended[0].Reason != aiops.NewUsualExpired {
			t.Errorf("到期：%+v", ended)
		}
	})
	t.Run("主控重启之后照旧认着", func(t *testing.T) {
		c, _, row := start(t)
		c.tracker = NewTracker(c)
		c.tracker.LoadAccepted([]aiops.NewUsual{row})
		if spans := c.play(time.Hour); len(spans) > 0 {
			t.Errorf("重启之后又说：%s", said(spans))
		}
	})
	t.Run("P99 过线的那一条也按认下的看", func(t *testing.T) {
		c, _, row := start(t)
		c.tracker.Accept([]aiops.NewUsual{row})
		c.play(5 * time.Minute)
		if !c.tracker.UsuallySlow("east", keyOf("cart"), keyOf("cart"), 1.2*row.P99Ms, c.now) {
			t.Error("P99 在认下的上下，该算平时就这样")
		}
	})
	t.Run("认的是整个服务：各接口不再另说", func(t *testing.T) {
		shop := shopWithLogin(0.04)
		c := newSimCluster(t, shop)
		c.play(calmFirst)
		for _, op := range shop.ops {
			op.slower = from(c.now, 3, time.Time{})
		}
		c.play(25 * time.Hour)
		now := c.tracker.Current("east", keyOf("cart"), c.now)
		if len(now) != 1 || now[0].Usual.OnlyOperation {
			t.Fatalf("现在在变差的：%+v", now)
		}
		row := aiops.NewUsual{ID: 4, ClusterID: "east", ServiceKey: now[0].Service, EntityKey: now[0].Entity, Metric: now[0].Kind.Metric(), Numbers: now[0].Usual, P99Ms: now[0].P99Ms, AcceptedAt: c.now}
		c.tracker.Accept([]aiops.NewUsual{row})
		if spans := c.play(2 * time.Hour); len(spans) > 0 {
			t.Errorf("认下了还说：%s", said(spans))
		}
	})
}

// 是它调用的服务带慢的：只说最底下那个
func TestSlowOperation_FromCallee(t *testing.T) {
	cart, users := shopWithLogin(0.04), newShop("users", 11,
		&simOperation{name: "GET /me", rate: 8, median: 20, sigma: 0.4},
		&simOperation{name: "POST /verify", rate: 0.32, median: 700, sigma: 0.3})
	c := newSimCluster(t, cart, users)
	c.around.Calls = []Call{{From: keyOf("cart"), To: keyOf("users"), PerRequest: 1}}
	c.play(calmFirst)
	broke := c.now
	cart.op(opLogin).slower, users.op("POST /verify").slower = from(broke, 4, time.Time{}), from(broke, 5, time.Time{})
	spans := c.play(90 * time.Minute)
	if len(spans) != 1 || spans[0].service != keyOf("users") || spans[0].operation != "POST /verify" {
		t.Errorf("该只说被调用的：%s", said(spans))
	}
}

// 整个服务是被调用的服务里一个慢接口带慢的：那个接口已经说出来了的，不再说调用方；两边一起开始的，调用方先看得出来，照旧先说它，说过的不收回
func TestSlowOperation_CalleeDragsWholeService(t *testing.T) {
	setup := func() (*simCluster, *simShop, *simShop) {
		cart := newShop("cart", 7, &simOperation{name: opItems, rate: 2, median: 60, sigma: 0.4})
		users := newShop("users", 11, &simOperation{name: "GET /me", rate: 48, median: 20, sigma: 0.4}, &simOperation{name: "POST /verify", rate: 2, median: 700, sigma: 0.3})
		c := newSimCluster(t, cart, users)
		c.around.Calls = []Call{{From: keyOf("cart"), To: keyOf("users"), PerRequest: 1}}
		c.play(calmFirst)
		return c, cart, users
	}
	who := func(spans []toldSpan) (out []string) {
		for _, s := range spans {
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(s.service, "shop/service/"), "@prod")+" "+s.operation)
		}
		return out
	}
	c, cart, users := setup()
	broke := c.now
	users.op("POST /verify").slower = func(at time.Time) float64 { // 先慢到三倍，四十分钟后又慢了三倍，这时才拖得动整个 cart
		return from(broke, 3, time.Time{})(at) * from(broke.Add(40*time.Minute), 3, time.Time{})(at)
	}
	c.play(40 * time.Minute)
	cart.op(opItems).slower = from(c.now, 3, time.Time{})
	if got := who(c.play(time.Hour)); len(got) != 1 || got[0] != "users POST /verify" {
		t.Errorf("被调用的早说过了：%v", got)
	}

	c, cart, users = setup()
	users.op("POST /verify").slower, cart.op(opItems).slower = from(c.now, 6, time.Time{}), from(c.now, 3, time.Time{})
	spans := c.play(90 * time.Minute)
	if got := who(spans); len(got) != 2 || got[0] != "cart " || spans[0].from > 15*time.Minute || spans[0].to < 90*time.Minute-simSlot || got[1] != "users POST /verify" {
		t.Errorf("一起开始的：%s", said(spans))
	}
}

// 登录说过慢之后，被调用的服务出事、把整个服务都带慢了：整个服务不说（说被调用的），登录还慢着，不能当它好了
func TestSlowOperation_StaysWhenWholeServiceIsDragged(t *testing.T) {
	cart, users := shopWithLogin(0.04), newShop("users", 11, &simOperation{name: "GET /me", rate: 8, median: 40, sigma: 0.4})
	c := newSimCluster(t, cart, users)
	c.around.Calls = []Call{{From: keyOf("cart"), To: keyOf("users"), PerRequest: 1}}
	c.play(calmFirst)
	cart.op(opLogin).slower = from(c.now, 4, time.Time{})
	c.play(time.Hour)
	cart.op(opItems).slower, users.op("GET /me").slower = from(c.now, 10, time.Time{}), from(c.now, 10, time.Time{})
	spans := c.play(time.Hour)
	if len(spans) != 2 || spans[0].operation != opLogin || spans[0].to < time.Hour-simSlot || spans[1].service != keyOf("users") {
		t.Errorf("说了：%s", said(spans))
	}
}

// 平时怎样的都有：零散慢得厉害的、九十五分位刚好卡在快慢之间的，两天里一个都没变，一个都不说
func TestSlowOperation_NothingChanged(t *testing.T) {
	if withoutRace.Rerun(t, "TestSlowOperation_NothingChanged") {
		return
	}
	var ops []*simOperation
	for i := range 40 {
		sigma := []float64{0.35, 0.7, 1, 1.3}[i%4]
		ops = append(ops, &simOperation{name: fmt.Sprintf("GET /r/%d", i), rate: 0.06 * math.Pow(1.12, float64(i)), median: 20 * float64(1+i%7*i%7), sigma: sigma})
	}
	c := newSimCluster(t, newShop("mixed", 21, ops...))
	if spans := c.play(48 * time.Hour); len(spans) > 0 {
		t.Errorf("什么都没变，说了：%s", said(spans))
	}
}

// slowEverywhere 五十个服务各一百个接口，每个服务有五个平时就慢的：要一直拿它们和自己平时比
type slowEverywhere struct{ manyOperations }

func (m *slowEverywhere) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	out, all := &cluster.ServicesHour{}, m.row
	all.Count *= int64(m.each)
	for s := range m.services {
		out.Services = append(out.Services, apm.HourService{Hour: hour.Unix(), Name: fmt.Sprintf("app-%d", s), Namespace: "shop", Environment: "prod", RequestStats: all})
	}
	return out, nil
}

// 接口到了上限的集群：平时一份快照多花多久、读过的留着占多少
func BenchmarkSlowOperations_FiveThousand(b *testing.B) {
	m := &slowEverywhere{manyOperations{services: 50, each: 100, row: latencyAround(40, 0.5, 400), apart: true}}
	otel := &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{}}
	for s := range 50 {
		name := fmt.Sprintf("app-%d", s)
		otel.APMServices = append(otel.APMServices, apm.APMService{Namespace: "shop", Name: name, Environment: "prod", SpanCount: 10000, AvgDurationMs: 45, P50Ms: 40, P95Ms: 90, P99Ms: 130})
		for o := range 100 {
			row := apm.OperationStats{ServiceName: name, Namespace: "shop", Environment: "prod", OperationName: fmt.Sprintf("GET /items/%d", o), SpanCount: 100, AvgDurationMs: 45, P50Ms: 40, P95Ms: 90, P99Ms: 130}
			if o < 5 {
				row.P95Ms, row.P99Ms = 170, 200
			}
			otel.APMOperations = append(otel.APMOperations, row)
		}
	}
	tracker, now := NewTracker(m), simEpoch.Add(simStart+10*time.Hour)
	held := func() uint64 {
		var stats runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	round := func() {
		now = now.Add(simSlot)
		otel.Freshness.MetricsAt = now
		tracker.Observe(Round{ClusterID: "east", At: now, OTel: otel, Around: quietAround()})
	}
	for range 6 { // 二十四个小时分几份读完
		round()
	}
	reading := held()
	for range 50 { // 过了二十分钟，整个集群的那几份放下，只留跟着看的几个接口的
		round()
	}
	settled := held()
	asked := m.asked
	b.ResetTimer()
	for b.Loop() {
		round()
	}
	b.ReportMetric(float64(reading)/(1<<20), "MiB-reading")
	b.ReportMetric(float64(settled)/(1<<20), "MiB-settled")
	b.ReportMetric(float64(m.asked-asked)/(float64(b.N)*simSlot.Hours()), "reads/hour")
	runtime.KeepAlive(tracker)
}
