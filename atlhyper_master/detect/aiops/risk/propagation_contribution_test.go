package risk

import (
	"math"
	"strconv"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// replicaGraph 一个服务选中 n 个 Pod，只有第一个 Pod 有风险（1）；服务自身分为 self
func replicaGraph(n int) (*aiops.DependencyGraph, string, string) {
	g := aiops.NewDependencyGraph("cluster-a")
	svc := svcKey("checkout")
	g.AddNode(svc, "service", "shop", "checkout", nil)
	for i := 0; i < n; i++ {
		name := "checkout-" + strconv.Itoa(i)
		g.AddNode(aiops.EntityKey("shop", "pod", name), "pod", "shop", name, nil)
		g.AddEdge(svc, aiops.EntityKey("shop", "pod", name), "selects", 1)
	}
	g.RebuildIndex()
	return g, svc, aiops.EntityKey("shop", "pod", "checkout-0")
}

// 给 AI 的「贡献」是评分算出来的净增加：传到某个实体的各条路径的贡献之和 = 它的最终分 − 它自身的分；
// 自身分已经高过传播项（传播没生效）时为 0；路径另带依赖本身的风险
func TestPropagate_ContributionIsScoreIncrease(t *testing.T) {
	for _, c := range []struct {
		replicas int
		self     float64
	}{{1, 0}, {10, 0}, {100, 0}, {10, 0.9}} {
		g, svc, pod := replicaGraph(c.replicas)
		weighted := map[string]float64{pod: 1, svc: c.self}
		final, paths := Propagate(g, weighted, 0.6)
		sum, n := 0.0, 0
		for _, p := range paths {
			if p.To != svc {
				continue
			}
			n++
			sum += p.Contribution
			if p.From == pod && p.DependencyRisk != 1 {
				t.Errorf("%+v：依赖本身的风险要是 1，得到 %v", c, p.DependencyRisk)
			}
		}
		if n == 0 {
			t.Fatalf("%+v：要有传到服务的路径", c)
		}
		if want := final[svc] - c.self; math.Abs(sum-want) > 1e-9 {
			t.Errorf("%+v：贡献之和 %.4f，最终分减自身分 %.4f", c, sum, want)
		}
	}
}
