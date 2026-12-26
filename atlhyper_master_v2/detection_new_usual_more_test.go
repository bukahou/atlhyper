package atlhyper_master_v2

import (
	"testing"
	"time"
)

// 平时就失败百分之一点六的服务，变成百分之七：过了固定的线，却不到平时的五倍，不是「持续变差」。满一天也认得了；认下之后不再报，又差很多照样报
func TestNewUsual_FixedErrorLine(t *testing.T) {
	if withoutRace.Rerun(t, "TestNewUsual_FixedErrorLine") {
		return
	}
	t.Parallel()
	var accepted, worse time.Time
	out := playDetection(t, detectionScenario{name: "过了固定线的认作新的平时", world: func(w *sceneWorld) { w.app("checkout").failing = 0.016 },
		play: func(p *detectionPlay) {
			a := p.w.app("checkout")
			a.fails = steps(p.broke, 0.016, 0.07)
			p.coarse(25 * time.Hour)
			if _, items := p.accept(t, checkoutService); len(items) != 1 || items[0].Usual.Now == nil || *items[0].Usual.Now < 5 || *items[0].Usual.Now > 9 || items[0].Usual.SameTime == nil {
				t.Errorf("认下的应是错误率百分之七上下，带着平时多少：%+v", items)
			}
			accepted = time.Now()
			p.coarse(24 * time.Hour)
			worse = time.Now()
			a.fails = steps(worse, 0.07, 0.4)
			p.live(30 * time.Minute)
		}})
	for _, inc := range out.ofSubject(checkoutService) {
		if inc.at.After(accepted) && inc.at.Before(worse) {
			t.Errorf("认下之后又开了：%s", spanText(inc.at.Sub(accepted)))
		}
	}
	if told := out.toldAfter(accepted.Add(time.Hour), checkoutService); len(told) == 0 || told[0].at.Before(worse) || told[0].at.After(worse.Add(15*time.Minute)) {
		t.Errorf("认下之后安静，差到四成一刻钟之内要告诉人，得 %v", told)
	}
}

// 认下「错误率一成三」之后，从外面打它也是一成三的机会失败：碰巧连着三次的不算打不开；真的打不开了照样报
func TestNewUsual_EntryFailsByChance(t *testing.T) {
	if withoutRace.Rerun(t, "TestNewUsual_EntryFailsByChance") {
		return
	}
	t.Parallel()
	const entry = "shop/ingress/cart"
	var accepted, down time.Time
	out := playDetection(t, detectionScenario{name: "认下失败率之后的外部探测",
		play: func(p *detectionPlay) {
			a := p.w.app("cart")
			a.fails = steps(p.broke, 0.002, 0.13)
			p.coarse(25 * time.Hour)
			p.accept(t, "shop/service/cart@prod")
			accepted = time.Now()
			p.coarse(48 * time.Hour)
			down = time.Now()
			p.w.cutOff = steps(down, 0, 1)
			p.live(20 * time.Minute)
		}})
	reported := false
	for _, inc := range out.ofSubject(entry) {
		if inc.at.After(accepted) && inc.at.Before(down) {
			t.Errorf("认下 %s 之后说打不开", spanText(inc.at.Sub(accepted)))
		}
		reported = reported || inc.at.After(down) && inc.at.Before(down.Add(8*time.Minute))
	}
	if !reported {
		t.Error("真的打不开了，八分钟之内要报")
	}
}
