package releasecompare_test

import (
	"cmp"
	"math"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 发布之后说的变没变差，与真相一致不一致。said 是现在说的；wrong 写着现在哪里说得不对（空 = 对）

func usualUpTo(p99 float64) func(int) []model.ServiceMetricRange {
	return func(int) []model.ServiceMetricRange {
		return []model.ServiceMetricRange{{Metric: "apm_error_rate", High: 1}, {Metric: aiops.MetricAPMP99Latency, High: p99}}
	}
}

// mixOf 每分钟 60 个请求，其中 slow(m) 个是慢的接口（800 毫秒），其余 40 毫秒
func mixOf(slow func(m int) int) func(int) []float64 {
	return func(m int) []float64 {
		each := make([]float64, 60)
		for i := range each {
			if each[i] = 40; i < slow(m) {
				each[i] = 800
			}
		}
		return each
	}
}

// everyDay 每天这一段（按分钟，第 0 分钟是放的那天早上九点）都是 in，其余是 out
func everyDay(from, to int, in, out float64) func(int) float64 {
	const day = 24 * 60
	return func(m int) float64 { return between(from, to, in, out)(((m % day) + day) % day) }
}

// pages 主要是程序之间的请求；发布之后有人开着页面，看得多的那几样自己就慢。每个接口都比以前快
func pages() *playApp {
	op := func(name string, perHalfHour, more, was, now float64) playOp {
		return playOp{name: name, even: true, perMin: between(shipped, 9999, more/30, perHalfHour/30), ms: between(shipped, 9999, now, was)}
	}
	a := app("cart")
	a.ops = []playOp{op("POST /snapshot", 240, 240, 83, 26), op("GET /services", 50, 208, 17, 4), op("GET /overview", 50, 208, 22, 6), op("GET /logs/histogram", 2, 51, 112, 79), op("GET /errors", 1, 26, 241, 174)}
	a.usual = usualUpTo(150)
	return a.mixed()
}

// quick 每个请求不到一毫秒的服务：发布前后的个数与分位照着一次真的发布（半小时 2118 → 1451 个，P50 0.23 → 0.59、P95 0.63 → 0.91、P99 0.89 → 1.39 毫秒）
func quick() *playApp {
	// 一分钟里的 n 个请求按这几个分位排开，中间的按直线
	along := func(n int, at ...[2]float64) []float64 {
		each := make([]float64, n)
		for i := range each {
			q := (float64(i) + 0.5) / float64(n)
			for k := 1; k < len(at); k++ {
				if a, b := at[k-1], at[k]; q <= b[0] {
					each[i] = a[1] + (b[1]-a[1])*(q-a[0])/(b[0]-a[0])
					break
				}
			}
		}
		return each
	}
	before := along(71, [2]float64{0, .1}, [2]float64{.5, .23}, [2]float64{.95, .63}, [2]float64{.99, .89}, [2]float64{1, 1})
	after := along(48, [2]float64{0, .2}, [2]float64{.5, .59}, [2]float64{.95, .91}, [2]float64{.99, 1.39}, [2]float64{1, 1.5})
	a := app("auth")
	a.usual = usualUpTo(1.2)
	a.calls = func(m int) []float64 {
		if m >= shipped {
			return after
		}
		return before
	}
	return a
}

// evenly 每个请求差不多快：发布前 was 毫秒，之后 now 毫秒
func evenly(was, now, usual float64) func() *playApp {
	return func() *playApp {
		a := app("cart")
		a.ops = []playOp{{name: "GET /cart", even: true, perMin: steady(48), ms: between(shipped, 9999, now, was)}}
		a.usual = usualUpTo(usual)
		return a.mixed()
	}
}

// callsPer 每半小时 n 个请求摊开，快慢像 50 毫秒以内的那几个依次轮着；extra 在第几分钟另外来一个多慢的
func callsPer(n func(m int) float64, extra map[int]float64, each ...float64) func(int) []float64 {
	return func(m int) (out []float64) {
		half := ((m % 30) + 30) % 30
		upTo := func(k int) int { return int(math.Floor(n(m) * float64(k) / 30)) }
		for i := upTo(half); i < upTo(half+1); i++ {
			out = append(out, each[i%len(each)])
		}
		if ms, ok := extra[m]; ok {
			out = append(out, ms)
		}
		return out
	}
}

// signIns 用得少的服务，个数与快慢照着一次真的发布：发布前半小时 103 个（中位数 34、P95 50 毫秒）、没有登录；
// 发布后半小时 177 个，其中登录 9 个、每个 400–480 毫秒（发布前一小时来过十几次，一样快慢），另有取信息 1 个 611 毫秒、取权限 1 个 198 毫秒，其余照旧
func signIns(me map[int]float64, meNow ...float64) func() *playApp {
	return func() *playApp {
		usual := []float64{30, 34, 31, 38, 28, 34, 33, 36, 29, 50, 34, 32}
		op := func(name string, was, now float64, extra map[int]float64, each ...float64) playOp {
			return playOp{name: name, calls: callsPer(between(shipped, 9999, now, was), extra, each...)}
		}
		login := func(m int) []float64 {
			if m >= shipped-31 && m < shipped { // 发布前这半小时一个都没有
				return nil
			}
			return callsPer(between(shipped, 9999, 9, 7), nil, 410, 480, 400, 455, 430)(m)
		}
		a := app("user")
		about := op("GET /me", 33, 54, me, usual...)
		if meNow != nil {
			was := about.calls
			now := callsPer(steady(54), nil, meNow...)
			about.calls = func(m int) []float64 {
				if m >= shipped {
					return now(m)
				}
				return was(m)
			}
		}
		a.ops = []playOp{op("POST /refresh", 37, 58, nil, usual...), about, op("GET /permissions", 33, 54, map[int]float64{shipped + 24: 198}, usual...), {name: "POST /login", calls: login}}
		a.usual = usualUpTo(120)
		return a.mixed()
	}
}

func TestClaims_AfterReleases(t *testing.T) {
	for _, c := range []struct {
		name  string
		app   func() *playApp
		play  func(p *play) // nil = 只发一版
		at    int           // 发布之后第几分钟看
		days  int           // 主控存着几天的按小时的统计（0 = 八天，-1 = 一个小时都没有）
		said  []string      // 新的在前
		wrong string
	}{
		{name: "发布前就在抖，之后一样抖", at: 40, said: []string{"1 | fine"}, app: func() *playApp {
			a := app("cart")
			a.ms = func(m int) float64 { return 55 + 30*math.Sin(float64(m)/3) }
			a.usual = usualUpTo(250)
			return a
		}},
		{name: "正好赶上每天的批处理：慢了七成，天天都这样", at: 40, said: []string{"1 | fine"}, app: func() *playApp {
			a := app("cart")
			a.ms = everyDay(shipped+2, shipped+90, 70, 40)
			return a
		}},
		{name: "正好赶上每天的批处理，新版自己又慢了一倍", at: 40, said: []string{"1 | still_worse/slower cart !"}, app: func() *playApp {
			a := app("cart")
			batch := everyDay(shipped+2, shipped+90, 70, 40)
			a.ms = func(m int) float64 { return batch(m) * between(shipped, 9999, 2, 1)(m) }
			return a
		}},
		{name: "前几天这个时候只有一天这么慢：不算每天都这样", at: 40, said: []string{"1 | still_worse/slower cart !"}, app: func() *playApp {
			a := app("cart")
			a.ms = func(m int) float64 {
				return max(between(shipped+2, 9999, 70, 40)(m), between(shipped-2*24*60, shipped-2*24*60+90, 300, 40)(m))
			}
			return a
		}},
		{name: "每天这个时候都失败几个，今天也一样多", at: 40, said: []string{"1 | fine"}, app: func() *playApp {
			a := app("cart")
			a.errPct = everyDay(shipped+2, shipped+90, 8, 0)
			return a
		}},
		{name: "登录变多了：慢的接口从五百分之一变成五分之一，各接口照旧", at: 40, said: []string{"1 | fine"}, app: func() *playApp {
			a := app("cart")
			a.ops = []playOp{{name: "GET /cart", perMin: steady(48), ms: steady(40)}, {name: "POST /login", perMin: between(shipped+3, 9999, 12, 0.1), ms: steady(800)}}
			return a.mixed()
		}},
		{name: "登录变多了，新版的登录又慢了三倍", at: 40, said: []string{"1 | still_worse/slower cart !"}, app: func() *playApp {
			a := app("cart")
			a.ops = []playOp{{name: "GET /cart", perMin: steady(48), ms: steady(40)}, {name: "POST /login", perMin: between(shipped+3, 9999, 12, 0.1), ms: between(shipped, 9999, 2400, 800)}}
			return a.mixed()
		}},
		{name: "新版多了一个慢接口，以前没见过", at: 40, said: []string{"1 | still_worse/slower cart !"}, app: func() *playApp {
			a := app("cart")
			a.ops = []playOp{{name: "GET /cart", perMin: steady(48), ms: steady(40)}, {name: "GET /export", perMin: between(shipped+1, 9999, 6, 0), ms: steady(900)}}
			return a.mixed()
		}},
		{name: "发布后有人开着页面：本来就慢的两个接口从半小时两三个变成七十多个，每个接口都比以前快，主控只存着一天的统计", at: 40, days: 1, said: []string{"1 | fine"}, app: pages},
		{name: "用得少的服务：登录多了几次，另外碰巧有两个慢的", at: 40, said: []string{"1 | fine"}, app: signIns(map[int]float64{shipped + 20: 611})},
		{name: "登录多了几次，另一个接口真的慢了，每个都慢", at: 40, said: []string{"1 | still_worse/slower user !"}, app: signIns(nil, 290, 330, 310, 350, 305)},
		{name: "登录多了几次，另一个接口五个里慢一个", at: 40, said: []string{"1 | still_worse/slower user !"}, app: signIns(nil, 30, 34, 31, 330, 28)},
		{name: "登录多了几次，另一个接口十个里慢一个", at: 40, said: []string{"1 | still_worse/slower user !"}, app: signIns(nil, 30, 34, 31, 330, 28, 34, 33, 36, 29, 50)},
		{name: "没有前几天的统计可比，也没有各接口的：照旧说变慢了", at: 40, days: -1, said: []string{"1 | still_worse/slower cart !"}, app: pages},
		{name: "每个请求不到一毫秒的，慢了零点几毫秒", at: 40, said: []string{"1 | fine"}, app: quick},
		{name: "从 3 毫秒到 6 毫秒，翻倍了可是没人感觉得到", at: 40, said: []string{"1 | fine"}, app: evenly(2, 4, 4)},
		{name: "从 30 毫秒到 60 毫秒，真的翻倍", at: 40, said: []string{"1 | still_worse/slower cart !"}, app: evenly(20, 40, 45)},
		{name: "从 15 毫秒到 30 毫秒，真的翻倍", at: 40, said: []string{"1 | still_worse/slower cart !"}, app: evenly(10, 20, 22)},
		{name: "只放一成给新版，新版慢五倍", at: 40, said: []string{"1 | still_worse/slower cart !"}, app: func() *playApp {
			a := app("cart")
			a.calls = mixOf(func(m int) int {
				if m >= shipped+1 {
					return 6
				}
				return 0
			})
			return a
		}},
		{name: "先放一成，四十分钟后全放开才出错", at: 75, said: []string{"1 | still_worse/errors cart !"}, app: func() *playApp {
			a := app("cart")
			a.errPct, a.held, a.swapped = between(shipped+40, 9999, 20, 0), shipped+40, shipped+42
			return a
		}},
		{name: "发坏了，八分钟后退回上一版", at: 45, said: []string{"1 | already_recovered/errors cart", "1 | recovered/errors cart"}, app: func() *playApp { return app("cart").fails(shipped, shipped+8) }, play: func(p *play) {
			p.until(shipped + 7)
			p.ship("v0", "cart")
		}},
		{name: "一天发十版，每版隔十二分钟，第六版出错", at: 150, said: []string{"1 | fine", "1 | replaced @12", "1 | replaced @12", "1 | replaced @12", "1 | replaced @12", "1 | replaced @12", "1 | replaced @12", "1 | replaced @12", "1 | replaced @12", "1 | replaced @12"}, app: func() *playApp { return app("cart").fails(shipped+60, shipped+72) }, play: func(p *play) {
			for i := 1; i < 10; i++ {
				p.until(shipped + 12*i - 1)
				p.ship([]string{"", "v2", "v3", "v4", "v5", "v6", "v7", "v8", "v9", "v10"}[i], "cart")
			}
		}, wrong: "第六版失败了百分之八，写的是没来得及看"},
		{name: "新版出错，发布后三分钟采集断了八分钟", at: 40, said: []string{"1 | still_worse/errors cart !"}, app: func() *playApp {
			a := app("cart").fails(shipped, 9999)
			a.perMin = between(shipped+3, shipped+11, 0, 20)
			return a
		}},
		{name: "发布后一个请求都没有了，之前每分钟二十个", at: 40, said: []string{"1 | still_worse/gone cart !"}, app: func() *playApp {
			a := app("cart")
			a.perMin = between(-9*24*60, shipped+1, 20, 0)
			return a
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := shipOne(t, c.app())
			if c.days != 0 {
				p.history = max(c.days, 0)
			}
			if c.play != nil {
				c.play(p)
			}
			p.until(shipped + c.at)
			if got := p.said(); !slices.Equal(got, c.said) {
				t.Errorf("写的 %q，原来是 %q（原来哪里不对：%s）", got, c.said, cmp.Or(c.wrong, "没有"))
			}
		})
	}
}
