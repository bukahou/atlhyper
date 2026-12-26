package releasecompare_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/releasecompare"
)

// 只在换版那几分钟慢一下、错几个，之后正常的：不算发布之后变差；换完之后还慢、还出错的照旧

// coldStart 每分钟十几个请求、都在 30 毫秒上下，平时 P99 最多 41.29；换版后第二分钟有 5 个慢的（刚起来，缓存还空着）
func coldStart(name string) *playApp {
	a := app(name)
	a.calls = func(m int) []float64 {
		each := []float64{20, 20, 20, 21, 21, 22, 22, 24, 27, 28}
		if m >= shipped {
			each = append(each, 20, 21, 23, 25)
		}
		if m == shipped+1 {
			copy(each, []float64{52, 80, 110, 131.6, 157})
		}
		return each
	}
	a.usual = func(int) []model.ServiceMetricRange {
		return []model.ServiceMetricRange{{Metric: "apm_error_rate", High: 1.5}, {Metric: aiops.MetricAPMP99Latency, High: 41.29}}
	}
	return a
}

func TestSwitching_ColdStart(t *testing.T) {
	t.Parallel()
	p := shipOne(t, coldStart("checkout"))
	p.want(shipped+16, "1 | blip/slower")
	notBlamed(p, "checkout")
	p.want(shipped+40, "1 | blip/slower")
	notBlamed(p, "checkout")
}

// 四个副本慢慢换了十分钟，这期间慢，换完就好了：按 K8s 写的换完的时刻看；没报什么时候换完的只当五分钟
func TestSwitching_TenMinutesToSwap(t *testing.T) {
	t.Parallel()
	a := app("checkout").slow(shipped, shipped+10)
	a.swapped = shipped + 10
	p := shipOne(t, a)
	p.want(shipped+16, "1 | blip/slower")
	p.want(shipped+40, "1 | blip/slower")
	notBlamed(p, "checkout")
	shipOne(t, app("cart").slow(shipped, shipped+10)).want(shipped+16, "1 | still_worse/slower cart !")
}

// 换版时有几个失败、之后没有：变更里写出失败了几个，不标黄
func TestSwitching_FailsWhileSwapping(t *testing.T) {
	t.Parallel()
	a := app("checkout")
	a.errPct = between(shipped, shipped+2, 30, 0)
	a.swapped = shipped + 1
	p := shipOne(t, a)
	p.want(shipped+16, "1 | blip/errors checkout (12)")
	p.want(shipped+40, "1 | blip/errors checkout (12)")
	notBlamed(p, "checkout")
	if _, in := p.detail("checkout"); in.Headline.Code != insight.CodeServiceOK || len(in.Detail) != 0 {
		t.Errorf("详情顶上照说正常：%+v %+v", in.Headline, in.Detail)
	}
	// 发布卡片：换版那几分钟错了几个、换完之后那一段的数
	card, err := releasecompare.NewReleaseComparer(releasecompare.Deps{Snapshots: p, Changes: p.q, APM: p, Now: p.now}).ServiceReleases(t.Context(), playCluster, "shop", "checkout", p.now().Add(-2*time.Hour), p.now())
	if err != nil {
		t.Fatal(err)
	}
	c := card.Releases[0].Compare
	if c.Verdict.Status != model.ReleaseVerdictBlip || !c.Verdict.Metrics[0].Blip || *c.Switching != (model.ReleaseSwitching{Minutes: 4, Requests: 80, Failed: 12}) || c.Settled.Requests != 520 || c.Settled.ErrorPct != 0 {
		t.Errorf("%+v %+v %+v", c.Verdict, c.Switching, c.Settled)
	}
	body, err := json.Marshal(card)
	if err != nil {
		t.Fatal(err)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/observe/services/{namespace}/{name}/releases", http.StatusOK, body)
}

// 先看的那一次说换版时出过错的，满 30 分钟时不因为请求多了、冲淡了就不提；慢了一下的一样
func TestSwitching_StillSaidAtTheEnd(t *testing.T) {
	t.Parallel()
	a := app("checkout")
	a.errPct = between(shipped, shipped+2, 10, 0) // 头 15 分钟合起来 1.3%，30 分钟合起来 0.7%，平时最多 1%
	p := shipOne(t, a)
	p.want(shipped+16, "1 | blip/errors checkout (4)")
	p.want(shipped+40, "1 | blip/errors checkout (4)")
	if len(p.asked) != 6 {
		t.Errorf("查了 %d 次", len(p.asked))
	}
	b := app("cart")
	b.calls = func(m int) []float64 { // 头 15 分钟里 300 个有 5 个慢的，30 分钟里 600 个
		each := make([]float64, 20)
		for i := range each {
			each[i] = 40
		}
		if m == shipped+1 {
			copy(each, []float64{300, 300, 300, 300, 300})
		}
		return each
	}
	q := shipOne(t, b)
	q.want(shipped+16, "1 | blip/slower")
	q.want(shipped+40, "1 | blip/slower")
}

// 换完之后还慢、还出错：时刻、颜色都不变
func TestSwitching_StillWorseAfterwards(t *testing.T) {
	t.Parallel()
	for _, swapped := range []int{0, shipped + 1, shipped + 8} {
		slow, fails := app("checkout").slow(shipped, 9999), app("checkout").fails(shipped, 9999)
		slow.swapped, fails.swapped = swapped, swapped
		shipOne(t, slow).want(shipped+16, "1 | still_worse/slower checkout !")
		shipOne(t, fails).want(shipped+16, "1 | still_worse/errors checkout !")
	}
}

// 换得太慢，换完之后剩不下几个请求：写看不出，不硬判
func TestSwitching_NothingLeftToJudge(t *testing.T) {
	t.Parallel()
	for _, swapped := range []int{shipped + 27, 9999} {
		a := app("checkout").slow(shipped, 9999)
		a.swapped = swapped
		p := shipOne(t, a)
		p.want(shipped+20, "1 | watching @20")
		p.want(shipped+40, "1 | few_after_switch")
		notBlamed(p, "checkout")
	}
	// 换得慢、但一直没变差的，不用等换完
	calm := app("cart")
	calm.swapped = shipped + 27
	shipOne(t, calm).want(shipped+40, "1 | fine")
}

// fewCalls 两分钟五个请求；slow 说第几分钟的第几个有多慢
func fewCalls(name string, slow func(m, i int) float64) *playApp {
	a := app(name)
	a.calls = func(m int) []float64 {
		each := make([]float64, 2+m%2)
		for i := range each {
			each[i] = slow(m, i)
		}
		return each
	}
	return a
}

// 只有几十个请求、碰巧两个特别慢：不算变慢；大家都慢了三倍的照样看得出
func TestSwitching_FewRequests(t *testing.T) {
	t.Parallel()
	chance := fewCalls("checkout", func(m, i int) float64 {
		if i == 0 && (m == shipped+12 || m == shipped+20) {
			return 5000
		}
		return 80
	})
	shipOne(t, chance).want(shipped+40, "1 | fine")
	slow := fewCalls("cart", func(m, _ int) float64 {
		if m >= shipped {
			return 240
		}
		return 80
	})
	shipOne(t, slow).want(shipped+40, "1 | still_worse/slower cart !")
}

// 请求很多、一百个里真的慢了一两个（P95 没动）：仍判变差
func TestSwitching_OnePercentReallySlow(t *testing.T) {
	t.Parallel()
	a := app("checkout")
	a.calls = func(m int) []float64 {
		each := make([]float64, 100)
		for i := range each {
			each[i] = 40
		}
		if m >= shipped {
			each[0], each[m%50+1] = 900, 900
		}
		return each
	}
	p := shipOne(t, a)
	p.want(shipped+16, "1 | still_worse/slower checkout !")
	p.want(shipped+40, "1 | still_worse/slower checkout !")
}

// 一次带几个服务：换版时出过错的点名，慢了一下的只写几个；有变差了的时，出过错的照样写
func TestSwitching_SeveralServices(t *testing.T) {
	t.Parallel()
	failed := app("cart")
	failed.errPct = between(shipped, shipped+2, 30, 0)
	apps := []*playApp{failed, timed("search", between(shipped, shipped+2, 400, 40)), timed("web", between(shipped, shipped+2, 400, 40)), app("worker")}
	names := []string{"cart", "search", "web", "worker", "ledger"}
	p := newPlay(t, apps...)
	p.until(shipped-1).ship("v1", names...)
	p.want(shipped+40, "4 | blip/errors x1 cart (12); blip/slower x2; fine x1")
	q := newPlay(t, append(apps, app("ledger").slow(shipped, 9999))...)
	for _, a := range apps {
		a.image = a.name + ":v0"
	}
	q.until(shipped-1).ship("v1", names...)
	q.want(shipped+40, "5 | still_worse/slower x1 ledger; blip/errors x1 cart (12) !")
}
