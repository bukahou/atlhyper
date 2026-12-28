package gateway

import (
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/database"
)

// 审计路由用到的动作与对象名都在规格的枚举里：界面的翻译表按枚举定义，漏一个编译不过；
// 这里保证新加的审计路由不会带进一个枚举之外（因此界面没有翻译）的名字
func TestAuditNames_InSpec(t *testing.T) {
	doc, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	enum := func(name string) map[string]bool {
		ref, ok := doc.Components.Schemas[name]
		if !ok {
			t.Fatalf("规格里没有 %s", name)
		}
		out := map[string]bool{}
		for _, v := range ref.Value.Enum {
			out[v.(string)] = true
		}
		return out
	}
	actions, resources := enum("AuditActionName"), enum("AuditResourceName")
	r, _ := testRouterWithSpecs(t)
	n := 0
	for _, s := range r.specs {
		if !s.audited {
			continue
		}
		n++
		if !actions[s.auditAction] {
			t.Errorf("%s %s 的审计动作 %q 不在 AuditActionName", s.method, s.path, s.auditAction)
		}
		if !resources[s.auditResource] {
			t.Errorf("%s %s 的审计对象 %q 不在 AuditResourceName", s.method, s.path, s.auditResource)
		}
	}
	// 不由路由登记的：处理函数改写的、系统自己写的
	for _, name := range []string{database.AuditActionApply, database.AuditActionApprove, database.AuditActionReject, database.AuditActionExpire, database.AuditActionRefuse} {
		if !actions[name] {
			t.Errorf("审计动作 %q 不在 AuditActionName", name)
		}
	}
	for _, name := range []string{database.AuditResourceApplication, database.AuditResourcePreapproved, database.AuditResourceGuestWrite} {
		if !resources[name] {
			t.Errorf("审计对象 %q 不在 AuditResourceName", name)
		}
	}
	if n == 0 {
		t.Fatal("没有登记到审计路由（阳性对照）")
	}
}
