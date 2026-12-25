package sustained

import (
	"testing"
	"time"
)

// 遥测断断续续（通两分半、断两分半，反复），其间一个服务一个请求都没有：数据在来的时候加起来够久就报
func TestNoRequests_WhileTelemetryFlickers(t *testing.T) {
	w := newSteadyWorld("orders", "front", "other")
	w.pass(70 * time.Minute)
	w.rate["orders"] = 0
	took := time.Duration(0)
	for ; took < 40*time.Minute; took += 5 * time.Minute {
		if len(w.pass(150*time.Second)) > 0 {
			break
		}
		w.gone = true
		w.pass(150 * time.Second)
		w.gone = false
	}
	if took < 4*time.Minute || took > 20*time.Minute {
		t.Errorf("没有请求 %v 才报", took)
	}
}

// 被调用的那个早就坏着，调用方过了一刻钟以上才自己变差：不是它带的
func TestAround_LongBrokenCalleeDoesNotExplain(t *testing.T) {
	w := newSteadyWorld("front", "orders", "other")
	w.around.Calls = []Call{{From: keyOf("front"), To: keyOf("orders"), PerRequest: 1}}
	w.pass(70 * time.Minute)
	w.fails["orders"] = 0.05
	want(t, "只有被调用的坏了", w.pass(40*time.Minute), "map[orders:[0]]")
	w.fails["front"] = 0.06
	want(t, "四十分钟之后调用方也坏了", w.pass(20*time.Minute), "map[front:[0] orders:[0]]")
	own := map[string]bool{}
	for _, f := range w.found {
		own[f.Entity] = f.OwnFault
	}
	if !own[keyOf("front")] || own[keyOf("orders")] {
		t.Errorf("后来的那个是自己坏的，早坏的那个不标：%v", own)
	}
}

// 被调用的一点点变慢，一个多小时里慢到十倍；调用方平时就慢，过了很久才过线：仍是被调用的带的
func TestAround_SlowlyWorseningCalleeExplains(t *testing.T) {
	w := newSteadyWorld("front", "orders", "other")
	w.around.Calls = []Call{{From: keyOf("front"), To: keyOf("orders"), PerRequest: 0.2}}
	w.pass(70 * time.Minute)
	for minute := range 70 {
		slower := 900 * float64(minute) / 70
		w.ms["orders"], w.ms["front"] = 100+slower, 100+0.2*slower
		for name, kinds := range w.pass(time.Minute) {
			if name != "orders" {
				t.Fatalf("第 %d 分钟报了 %s %v", minute, name, kinds)
			}
		}
	}
	want(t, "慢到十倍之后", w.pass(20*time.Minute), "map[orders:[1]]")
}
