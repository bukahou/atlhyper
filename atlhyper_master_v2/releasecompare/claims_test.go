package releasecompare_test

import (
	"cmp"
	"math"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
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
		{name: "没有前几天的统计可比，也没有各接口的：照旧说变慢了", at: 40, days: -1, said: []string{"1 | still_worse/slower cart !"}, app: pages},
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
		{name: "先放一成，四十分钟后全放开才出错", at: 75, said: []string{"1 | fine"}, app: func() *playApp {
			a := app("cart")
			a.errPct = between(shipped+40, 9999, 20, 0)
			return a
		}, wrong: "两成请求失败着，还写之后没有变差：半小时一过就不再看"},
		{name: "发坏了，八分钟后退回上一版", at: 45, said: []string{"1 | already_recovered/errors cart", "1 | replaced @8"}, app: func() *playApp { return app("cart").fails(shipped, shipped+8) }, play: func(p *play) {
			p.until(shipped + 7)
			p.ship("v0", "cart")
		}, wrong: "坏的那一版只写又发了一版，看不出它坏过"},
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
		{name: "发布后一个请求都没有了，之前每分钟二十个", at: 40, said: []string{"1 | few_samples"}, app: func() *playApp {
			a := app("cart")
			a.perMin = between(0, shipped+1, 20, 0)
			return a
		}, wrong: "请求全没了多半就是这一版弄的，只写请求太少看不出"},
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
