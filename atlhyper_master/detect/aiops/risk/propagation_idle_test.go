package risk

import (
	"testing"
)

// 最近没调用的边不参与传播：与图上没有这条边时逐位相同（含它本来会构成的环），边的先后也不影响；路径里不出现它
func TestPropagate_IdleEdgeSameAsAbsent(t *testing.T) {
	weighted := map[string]float64{svcKey("a"): 0.3, svcKey("b"): 0.9, svcKey("c"): 0.1}
	names := []string{"a", "b", "c"}
	without := callGraph(names, [][2]string{{"a", "b"}, {"b", "c"}})
	want, _ := Propagate(without, weighted, 0.6)

	for _, edges := range [][][2]string{
		{{"a", "b"}, {"b", "c"}, {"c", "a"}},
		{{"c", "a"}, {"b", "c"}, {"a", "b"}},
		{{"b", "c"}, {"c", "a"}, {"a", "b"}},
	} {
		g := callGraph(names, edges)
		for _, e := range g.Edges {
			e.Idle = e.From == svcKey("c") && e.To == svcKey("a") // c → a 很久没调用（有它时 a、b、c 成环）
		}
		got, paths := Propagate(g, weighted, 0.6)
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%v：%s = %v，没有这条边时 %v", edges, k, got[k], v)
			}
		}
		for _, p := range paths {
			if p.From == svcKey("a") && p.To == svcKey("c") {
				t.Errorf("%v：最近没调用的边出现在传播路径里：%+v", edges, p)
			}
		}
	}

	active := callGraph(names, [][2]string{{"a", "b"}, {"b", "c"}, {"c", "a"}})
	if got, _ := Propagate(active, weighted, 0.6); got[svcKey("c")] == want[svcKey("c")] {
		t.Error("对照：这条边在用时 c 的分应不同")
	}
}
