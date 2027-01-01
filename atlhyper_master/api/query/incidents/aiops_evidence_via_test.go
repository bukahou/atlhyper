package incidents

import "testing"

// 依赖行的调用方是拓扑节点 Id：带环境时拆出的服务名不带 '@'（按它向 Agent 取数据库语句与日志）
func TestSplitVia_NodeIDWithEnvironment(t *testing.T) {
	cases := []struct{ via, ns, name string }{
		{"shop/checkout@prod", "shop", "checkout"},
		{"shop/checkout", "shop", "checkout"},
	}
	for _, c := range cases {
		if ns, name := splitVia(c.via); ns != c.ns || name != c.name {
			t.Errorf("%q → %q %q", c.via, ns, name)
		}
	}
}
