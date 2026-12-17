package aiops

import (
	"slices"
	"testing"
)

// 不报命名空间的服务（命名空间为空串）：实体键用自己的占位，不再记成 default，也不与集群级对象的占位混；
// 拆键时命名空间为空串；记成 default 的旧键当别名读
func TestServiceKey_NoNamespace(t *testing.T) {
	key := ServiceKey("", "batch-job", "")
	if key != "_none/service/batch-job" {
		t.Fatalf("实体键：%q", key)
	}
	if got := EntityKey("", "service", "batch-job"); got != key {
		t.Errorf("EntityKey 同一个占位：%q", got)
	}
	if id, ok := ParseServiceKey(key); !ok || id.Namespace != "" || id.Name != "batch-job" {
		t.Errorf("拆键：%+v %v", id, ok)
	}
	if ns, typ, name := SplitEntityKey(key); ns != "" || typ != "service" || name != "batch-job" {
		t.Errorf("SplitEntityKey：%q %q %q", ns, typ, name)
	}
	if a := ServiceKeyAliases(key); !slices.Contains(a, "default/service/batch-job") {
		t.Errorf("记成 default 的旧键当别名：%v", a)
	}
	if a := ServiceKeyAliases(ServiceKey("", "batch-job", "prod")); !slices.Contains(a, "default/service/batch-job") || !slices.Contains(a, key) {
		t.Errorf("带环境时两种旧键都当别名：%v", a)
	}
	// 阳性对照：集群级对象、有命名空间的服务与以前一样
	if got := EntityKey("", "node", "node-a"); got != "_cluster/node/node-a" {
		t.Errorf("集群级对象：%q", got)
	}
	if got := ServiceKey("shop", "checkout", ""); got != "shop/service/checkout" {
		t.Errorf("有命名空间的服务：%q", got)
	}
	if a := ServiceKeyAliases("shop/service/checkout"); len(a) != 1 {
		t.Errorf("有命名空间、没报环境的没有别名：%v", a)
	}
}
