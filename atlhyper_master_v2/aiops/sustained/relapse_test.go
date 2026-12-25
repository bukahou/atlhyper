package sustained

import (
	"testing"
	"time"
)

// 好了之后又差：碰一下线不算，要和头一回一样够久；够久了的照样报，从又差的时候算起
func TestRelapse_NeedsAsLongAsTheFirstTime(t *testing.T) {
	w := newSteadyWorld("orders", "other")
	w.pass(70 * time.Minute)
	broken := func(rate float64) { w.fails["orders"] = rate }
	broken(0.04)
	want(t, "头一回", w.pass(20*time.Minute), "map[orders:[0]]")
	broken(0.001)
	want(t, "好了", w.pass(15*time.Minute), "map[]")

	broken(0.04)
	for range 4 { // 又差了四分钟就好
		want(t, "碰了一下线", w.pass(time.Minute), "map[]")
	}
	broken(0.001)
	for range 6 {
		want(t, "碰了一下线之后", w.pass(2*time.Minute), "map[]")
	}

	from := w.at
	broken(0.04)
	took := time.Duration(0)
	for len(w.pass(simSlot)) == 0 {
		if took += simSlot; took > 20*time.Minute {
			t.Fatal("又差了二十分钟还没报")
		}
	}
	if took < 8*time.Minute || took > 13*time.Minute {
		t.Errorf("又差之后 %v 才报，应与头一回差不多（十分钟上下）", took)
	}
	if since := w.found[0].Since; since.Before(from) || since.After(from.Add(4*time.Minute)) {
		t.Errorf("从又差的时候算起，得 %v（又差是 %v）", since, from)
	}

	broken(0.001)
	w.pass(20 * time.Minute)
	broken(0.3) // 每十个坏三个：头一回两分钟就算，又差的也是
	took = 0
	for len(w.pass(simSlot)) == 0 {
		if took += simSlot; took > 6*time.Minute {
			t.Fatal("坏得多的，又差了六分钟还没报")
		}
	}
}
