package releasecompare_test

import (
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/shared/model"
)

// 发布后请求几乎没了：发布前够数、之后不到一成。大家一起少了、发布前就没了、每天这个时候本来就没人用的不算；回来了写回来了
func TestGone(t *testing.T) {
	const always = -9 * 24 * 60
	perMin := func(f func(int) float64) *playApp { a := app("cart"); a.perMin = f; return a }
	steadyWeb := func() *playApp { a := app("web"); a.perMin = steady(100); return a }
	for _, c := range []struct {
		name  string
		cart  *playApp
		other *playApp // nil = 只有这一个服务
		first string   // 第 17 分钟写的（另一个服务没有发布）
		last  string   // 第 45 分钟
	}{
		{"新版一个请求都接不到", perMin(between(always, shipped+1, 20, 0)), steadyWeb(), "1 | still_worse/gone cart !", "1 | still_worse/gone cart !"},
		{"换版那两分钟旧的还在接，之后剩几个", perMin(func(m int) float64 {
			switch {
			case m < shipped+2:
				return 20
			case m%10 == 0:
				return 3
			}
			return 0
		}), steadyWeb(), "1 | still_worse/gone cart !", "1 | still_worse/gone cart !"},
		{"二十五分钟之后又接得到了", perMin(between(shipped+1, shipped+25, 0, 20)), steadyWeb(), "1 | still_worse/gone cart !", "1 | recovered/gone cart"},
		{"少了一半：到了没人用的时候", perMin(between(always, shipped+1, 20, 9)), steadyWeb(), "1 | fine_so_far @15", "1 | fine"},
		{"采集器停了，大家的请求一起没了", perMin(between(always, shipped+1, 20, 0)), func() *playApp {
			a := app("web")
			a.perMin = between(always, shipped+1, 100, 0)
			return a
		}(), "1 | watching @17", "1 | few_samples"},
		{"发布前十分钟就没了", perMin(between(always, shipped-10, 20, 0)), steadyWeb(), "1 | watching @17", "1 | no_requests"},
		{"每天这个时候都没人用", perMin(func(m int) float64 { return everyDay(shipped, shipped+240, 0.4, 20)(m) }), steadyWeb(), "1 | watching @17", "1 | few_samples"},
		{"本来就没几个请求", perMin(between(always, shipped+1, 0.5, 0)), steadyWeb(), "1 | watching @17", "1 | no_requests"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			apps := []*playApp{c.cart}
			if c.other != nil {
				apps = append(apps, c.other)
			}
			p := newPlay(t, apps...)
			p.until(shipped-1).ship("v1", "cart")
			p.want(shipped+17, c.first)
			p.want(shipped+45, c.last)
		})
	}
}

// 工具里写给模型的那一句带着数；退回之后请求回来了的，写在发坏的那一版上
func TestGone_SaidInWords(t *testing.T) {
	t.Parallel()
	a := app("cart")
	a.perMin = between(shipped+1, shipped+20, 0, 20)
	p := newPlay(t, a, app("web"))
	p.until(shipped-1).ship("v1", "cart")
	p.until(shipped + 17)
	row := p.rows()[0].Items[0]
	if got := releasecompare.DescribeAfter(row, p.now()); !strings.Contains(got, "请求几乎没了（每分钟从 20 个变成") || !strings.Contains(got, "现在还没好") {
		t.Errorf("写给模型的：%s", got)
	}
	if o := releasecompare.OutcomesOf(row, p.now()); len(o) != 1 || len(o[0].Worse) != 1 || o[0].Worse[0].Kind != model.ReleaseWorseGone || *o[0].Worse[0].Before != 20 {
		t.Errorf("%+v", o)
	}
	p.until(shipped+19).ship("v0", "cart")
	p.until(shipped + 60)
	if got := p.said(); !slices.Equal(got[1:], []string{"1 | recovered/gone cart"}) {
		t.Errorf("退回之后：%q", got)
	}
}
