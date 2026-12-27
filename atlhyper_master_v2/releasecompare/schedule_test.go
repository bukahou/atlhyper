package releasecompare_test

import (
	"slices"
	"testing"
)

// 换得慢的、先放一成的：等换完再看，从换完之后算起

// 换得太慢，到半小时剩不下几个请求：不在那时定下来，换完再看一刻钟、半小时
func TestSchedule_SlowSwap(t *testing.T) {
	t.Parallel()
	a := app("checkout").slow(shipped, 9999)
	a.swapped = shipped + 27
	p := shipOne(t, a)
	p.want(shipped+20, "1 | watching @20")
	p.want(shipped+40, "1 | watching @40")
	notBlamed(p, "checkout")
	p.want(shipped+47, "1 | still_worse/slower checkout !")
	p.want(shipped+90, "1 | still_worse/slower checkout !")
	if n := len(p.asked); n > 8 {
		t.Errorf("查了 %d 次：%v", n, p.asked)
	}
	// 只是换的时候慢，换完就好了
	b := app("cart").slow(shipped, shipped+27)
	b.swapped = shipped + 27
	q := shipOne(t, b)
	q.want(shipped+40, "1 | watching @40")
	q.want(shipped+47, "1 | fine_so_far @15")
	q.want(shipped+62, "1 | fine")
	// 一直没变差的
	calm := app("cart")
	calm.swapped = shipped + 27
	c := shipOne(t, calm)
	c.want(shipped+40, "1 | fine_so_far @15")
	c.want(shipped+62, "1 | fine")
	if n := len(c.asked); n != 5 {
		t.Errorf("换得慢的多看两次：%d 次 %v", n, c.asked)
	}
}

// 一直换不完：六个小时之后照已经看到的说，不再等；等的时候不反复查
func TestSchedule_NeverFinishes(t *testing.T) {
	t.Parallel()
	a := app("checkout").slow(shipped, 9999)
	a.swapped = 9999
	p := shipOne(t, a)
	p.want(shipped+300, "1 | watching @300")
	asked := len(p.asked)
	p.want(shipped+365, "1 | few_after_switch")
	if len(p.asked) != asked || asked > 6 {
		t.Errorf("查了 %d 次，到最后 %d 次", asked, len(p.asked))
	}
	calm := app("cart")
	calm.held = 9999
	q := shipOne(t, calm)
	q.want(shipped+300, "1 | fine_so_far @15")
	q.want(shipped+365, "1 | fine")
	if n := len(q.asked); n != 3 {
		t.Errorf("查了 %d 次", n)
	}
}

// 先放一成，过两个小时才全放开
func TestSchedule_Canary(t *testing.T) {
	t.Parallel()
	canary := func(name string, edit func(*playApp)) *play {
		a := app(name)
		a.held, a.swapped = shipped+120, shipped+122
		edit(a)
		return shipOne(t, a)
	}
	p := canary("cart", func(a *playApp) { a.errPct = between(shipped+121, 9999, 20, 0) })
	p.want(shipped+100, "1 | fine_so_far @15")
	p.want(shipped+145, "1 | still_worse/errors cart !")
	// 放一成时就看出变差了的：当时就说，之后不改口
	q := canary("cart", func(a *playApp) { a.ms = between(shipped, shipped+100, 150, 40) })
	q.want(shipped+17, "1 | still_worse/slower cart !")
	q.want(shipped+115, "1 | recovered/slower cart")
	q.want(shipped+170, "1 | recovered/slower cart")
	// 放一成时好了、全放开又变差了
	r := canary("cart", func(a *playApp) {
		a.ms = func(m int) float64 {
			return max(between(shipped, shipped+60, 150, 40)(m), between(shipped+121, 9999, 200, 40)(m))
		}
	})
	r.want(shipped+100, "1 | recovered/slower cart")
	r.want(shipped+145, "1 | still_worse/slower cart !")
	// 还没全放开就又发了一版：按已经看到的定下来
	s := canary("cart", func(*playApp) {})
	s.until(shipped + 80)
	s.ship("v2", "cart")
	s.until(shipped + 90)
	if got := s.said(); !slices.Equal(got, []string{"1 | watching @9", "1 | fine"}) {
		t.Errorf("%q", got)
	}
}

// 没到一刻钟就退回去的：坏过的写在发坏的那一版上；几分钟里没看出坏的、只在换版那几分钟错了几个的，仍写没来得及看
func TestSchedule_QuickFix(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		app   *playApp
		after int // 几分钟后又发了一版
		want  []string
	}{
		{"错了八分钟", app("cart").fails(shipped, shipped+8), 8, []string{"1 | already_recovered/errors cart", "1 | recovered/errors cart"}},
		{"慢了十二分钟", app("cart").slow(shipped, shipped+12), 12, []string{"1 | already_recovered/slower cart", "1 | recovered/slower cart"}},
		{"没有坏过，又发了一版", app("cart"), 8, []string{"1 | fine", "1 | replaced @8"}},
		{"四分钟就退回去了", app("cart").fails(shipped, shipped+4), 4, []string{"1 | already_recovered/errors cart", "1 | replaced @4"}},
		{"只在换版那两分钟错了几个", func() *playApp { a := app("cart"); a.errPct = between(shipped+1, shipped+3, 60, 0); return a }(), 7, []string{"1 | already_recovered/errors cart", "1 | replaced @7"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := shipOne(t, c.app)
			p.until(shipped + c.after - 1)
			p.ship("v2", "cart")
			p.until(shipped + 45)
			if got := p.said(); !slices.Equal(got, c.want) {
				t.Errorf("%q", got)
			}
			if n := len(p.asked); n > 7 {
				t.Errorf("查了 %d 次：%v", n, p.asked)
			}
		})
	}
}

// 换得慢，没换完就退回去了：退回之后好了的，说明是这一版的事
func TestSchedule_FixedBeforeSwapped(t *testing.T) {
	t.Parallel()
	a := app("cart").slow(shipped, shipped+22)
	a.swapped = shipped + 21
	p := shipOne(t, a)
	p.want(shipped+20, "1 | watching @20")
	p.until(shipped + 21)
	p.ship("v2", "cart")
	a.swapped = shipped + 24
	p.until(shipped + 45)
	if got := p.said(); !slices.Equal(got, []string{"1 | already_recovered/slower cart", "1 | recovered/slower cart"}) {
		t.Errorf("%q", got)
	}
}
