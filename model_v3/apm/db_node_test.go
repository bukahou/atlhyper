package apm

import "testing"

// 数据库节点的显示名：有库名时「系统:库名」，库名为空时只写系统（不留末尾的冒号）
func TestDatabaseNodeName(t *testing.T) {
	cases := []struct{ system, db, want string }{
		{"postgresql", "orders", "postgresql:orders"},
		{"redis", "", "redis"},
	}
	for _, c := range cases {
		if got := DatabaseNodeName(c.system, c.db); got != c.want {
			t.Errorf("%s/%q：%q，want %q", c.system, c.db, got, c.want)
		}
	}
}
