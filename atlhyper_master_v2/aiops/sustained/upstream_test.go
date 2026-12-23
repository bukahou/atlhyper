package sustained

import (
	"slices"
	"testing"
	"time"
)

// 一层层调下去的，最上面的请求少了：下面几层都不另报，隔几层都一样
func TestUpstream_OnlyTheTopOneIsReported(t *testing.T) {
	w := newSteadyWorld("front", "checkout", "orders", "stock", "other")
	w.around.Calls = []Call{{keyOf("front"), keyOf("checkout"), 1}, {keyOf("checkout"), keyOf("orders"), 1}, {keyOf("orders"), keyOf("stock"), 1}}
	w.pass(70 * time.Minute)
	for _, n := range []string{"front", "checkout", "orders", "stock"} {
		w.rate[n] = 0
	}
	for range 8 {
		want(t, "四层都没有请求", w.pass(10*time.Minute), "map[front:[2]]")
	}
}

// 占得少的上游出了事，说明不了请求为什么没了；占得多的才说明得了
func TestUpstream_ShareMatters(t *testing.T) {
	for _, tc := range []struct {
		name     string
		troubled string
		want     string
	}{
		{"占一成的在出事", "report", "map[orders:[2]]"},
		{"占九成的在出事", "front", "map[]"},
	} {
		w := newSteadyWorld("front", "report", "orders", "other")
		w.around.Calls = []Call{{keyOf("front"), keyOf("orders"), 0.9}, {keyOf("report"), keyOf("orders"), 0.1}}
		w.pass(70 * time.Minute)
		w.rate["orders"] = 0
		w.around.Troubled = func(e string) bool { return e == keyOf(tc.troubled) }
		want(t, tc.name, w.pass(20*time.Minute), tc.want)
	}
}

// 从外面打不开，入口后面的服务没了请求：不另报；多半请求来自别的服务时，入口说明不了
func TestUpstream_Entry(t *testing.T) {
	const entry = "shop/ingress/orders"
	for _, tc := range []struct {
		name string
		from []Call
		want string
	}{
		{"只有入口来的", nil, "map[]"},
		{"九成是别的服务来的", []Call{{keyOf("front"), keyOf("orders"), 0.9}}, "map[orders:[2]]"},
	} {
		w := newSteadyWorld("front", "orders", "other")
		w.around.Calls = slices.Concat([]Call{{entry, keyOf("orders"), 0}}, tc.from)
		w.pass(70 * time.Minute)
		w.rate["orders"] = 0
		w.around.Troubled = func(e string) bool { return e == entry }
		want(t, tc.name, w.pass(20*time.Minute), tc.want)
	}
}

// 已经报出来的，不因为后来上游也出了事就收掉（收掉会写成已恢复，请求却还没回来）；真的回来了才好
func TestUpstream_ReportedStaysUntilBack(t *testing.T) {
	w := newSteadyWorld("front", "orders", "other")
	w.around.Calls = []Call{{keyOf("front"), keyOf("orders"), 1}}
	w.pass(70 * time.Minute)
	w.rate["orders"] = 0
	want(t, "先报出来", w.pass(10*time.Minute), "map[orders:[2]]")
	w.around.Troubled = func(e string) bool { return e == keyOf("front") }
	want(t, "上游后来也出了事", w.pass(20*time.Minute), "map[orders:[2]]")
	w.rate["orders"] = w.usualRate
	want(t, "请求回来了", w.pass(20*time.Minute), "map[]")
}

// 上游好了，请求到下面还要一会儿：这一会儿不报
func TestUpstream_JustBack(t *testing.T) {
	w := newSteadyWorld("front", "orders", "other")
	w.around.Calls = []Call{{keyOf("front"), keyOf("orders"), 1}}
	w.pass(70 * time.Minute)
	w.rate["orders"] = 0
	w.around.Troubled = func(e string) bool { return e == keyOf("front") }
	want(t, "上游出着事", w.pass(30*time.Minute), "map[]")
	w.around.Troubled = func(string) bool { return false }
	want(t, "上游刚好", w.pass(3*time.Minute), "map[]")
	want(t, "上游好了很久，还是一个都没有", w.pass(5*time.Minute), "map[orders:[2]]")
}
