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

func TestRandomDatabase(t *testing.T) {
	for _, c := range []struct{ node, system, short string }{
		{"h2:0a1b2c3d-0000-4000-8000-000000000001", "h2", "0a1b2c3d"},
		{"mysql:orders", "", ""},
		{"redis", "", ""},
		{"postgresql:0a1b2c3d", "", ""},
	} {
		system, short, ok := RandomDatabase(c.node)
		if system != c.system || short != c.short || ok != (c.short != "") {
			t.Errorf("%s：%q %q %v", c.node, system, short, ok)
		}
	}
}
