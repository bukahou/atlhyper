package releasecompare_test

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// 发布之前就在变差的：不算到这次发布头上

// levels 从第几分钟起是多少（按先后给），之前是 40 毫秒
func levels(steps ...float64) func(int) float64 {
	return func(m int) float64 {
		v := 40.0
		for i := 0; i+1 < len(steps); i += 2 {
			if m >= int(steps[i]) {
				v = steps[i+1]
			}
		}
		return v
	}
}

func timed(name string, ms func(int) float64) *playApp {
	a := app(name)
	a.ms = ms
	return a
}

// notBlamed 清单上不标，总览不点名
func notBlamed(p *play, name string) {
	p.t.Helper()
	if row := rowOf(p.list(), name); row.Release != nil || row.Status.Code == model.ServiceReleaseWorse {
		p.t.Errorf("第 %d 分钟清单上不该写发布之后变差了：%+v %+v", p.min, row.Status, row.Release)
	}
}

// 20 分钟前出了事，发一版去修，只好了一点（P99 1200 → 1100，平时最多 200）
func TestAlready_FixDidNotHelp(t *testing.T) {
	t.Parallel()
	p := shipOne(t, timed("checkout", levels(shipped-20, 400, shipped, 367)))
	p.want(shipped+17, "1 | already_worse/slower checkout")
	p.want(shipped+40, "1 | already_worse/slower checkout")
	notBlamed(p, "checkout")
}

// 别处的数据库慢着，几个服务都跟着又慢又错，这时正好发了一版；八分钟前才开始坏的（前 30 分钟合起来只坏了一小半）也一样
func TestAlready_SomethingElseIsSlow(t *testing.T) {
	t.Parallel()
	a, b := timed("checkout", levels(shipped-8, 400)), timed("cart", levels(shipped-8, 400))
	a.errPct = between(shipped-8, 9999, 30, 0)
	p := newPlay(t, a, b)
	p.until(shipped-1).ship("v1", "checkout")
	p.want(shipped+40, "1 | already_worse/errors checkout; already_worse/slower checkout")
	notBlamed(p, "checkout")
}

// 新的一版发坏了，回退没管用：算在发坏的那一版上，不算在回退头上；后来好了也写在那一版上
func TestAlready_RollBackDidNotHelp(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped, shipped+80))
	bad := p.until(shipped + 21).rows()[0].At
	p.ship("v0", "checkout")
	p.want(shipped+24, "1 | watching @2", "1 | still_worse/slower checkout !") // 回退那次还没看出来：黄的不断开
	p.want(shipped+60, "1 | already_worse/slower checkout", "1 | still_worse/slower checkout !")
	if r := rowOf(p.list(), "checkout").Release; r == nil || r.At != bad {
		t.Errorf("清单写发坏的那一版（%s）：%+v", bad, r)
	}
	p.want(shipped+100, "1 | already_recovered/slower checkout", "1 | recovered/slower checkout")
	notBlamed(p, "checkout")
}

// 发坏了八分钟就又发了一版、没修好：第一版当时没来得及看，第二版说是之前就慢了，回头把第一版看完
func TestAlready_FirstOfTwoWasBad(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped, 9999))
	first := p.until(shipped + 7).rows()[0].At
	p.ship("v2", "checkout")
	p.want(shipped+12, "1 | watching @4", "1 | replaced @8")
	p.want(shipped+60, "1 | already_worse/slower checkout", "1 | still_worse/slower checkout !")
	if r := rowOf(p.list(), "checkout").Release; r == nil || r.At != first {
		t.Errorf("清单写第一版（%s）：%+v", first, r)
	}
}

// 变差了没好，之后又发了一版不相干的：还是写变差的那一版，不因为又发了一版就不提了
func TestAlready_LaterReleaseChangesNothing(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped, 9999))
	p.until(shipped+60).ship("v2", "checkout")
	p.until(shipped+75).ship("v3", "checkout") // 中间夹着一版
	p.want(shipped+130, "1 | already_worse/slower checkout", "1 | already_worse/slower checkout", "1 | still_worse/slower checkout !")
}

// 发布前有点慢（P99 240，平时最多 200），发布后又慢了三倍：仍算变差，从发布前最后几分钟写起
func TestAlready_MuchWorseAfterRelease(t *testing.T) {
	t.Parallel()
	p := shipOne(t, timed("checkout", levels(shipped-20, 80, shipped, 240)))
	p.want(shipped+40, "1 | still_worse/slower checkout !")
	if got := saidOf(rowOf(p.list(), "checkout")); got.metric != "p95Ms" || got.from != 120 || got.to != 360 {
		t.Errorf("从多少到多少：%+v", got)
	}
}

// 发布前就慢着，发布后好了
func TestAlready_ReleaseFixedIt(t *testing.T) {
	t.Parallel()
	p := shipOne(t, timed("checkout", levels(shipped-20, 400, shipped, 40)))
	p.want(shipped+17, "1 | already_recovered/slower checkout")
	p.want(shipped+40, "1 | already_recovered/slower checkout")
	_, in := p.detail("checkout")
	if in.Headline.Code != phrases.CodeServiceOK || len(in.Detail) == 0 || in.Detail[0].Code != phrases.CodeServiceReleaseFixed {
		t.Errorf("详情：%+v %+v", in.Headline, in.Detail)
	}
	// 换版后又过了几分钟才好的
	late := shipOne(t, timed("cart", levels(shipped-20, 400, shipped+6, 40)))
	late.want(shipped+17, "1 | already_worse/slower cart")
	late.want(shipped+40, "1 | already_recovered/slower cart")
}

// 发布前半小时里坏过一阵、早就好了，发布后又坏：算这次发布的，从好着的时候写起（不写成从 1200 毫秒变成 450 毫秒）
func TestAlready_EarlierTroubleWasOver(t *testing.T) {
	t.Parallel()
	p := shipOne(t, timed("checkout", levels(shipped-28, 400, shipped-20, 40, shipped, 150)))
	p.want(shipped+40, "1 | still_worse/slower checkout !")
	if got := saidOf(rowOf(p.list(), "checkout")); got.from != 60 || got.to != 225 {
		t.Errorf("从多少到多少：%+v", got)
	}
	// 早就好了、发布后也没事：与这次发布无关，不写「之后好了」
	calm := shipOne(t, timed("cart", levels(shipped-28, 400, shipped-20, 40)))
	calm.want(shipped+40, "1 | fine")
}
