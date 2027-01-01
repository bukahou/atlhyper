package sqlpart

import (
	"strings"
	"testing"
)

// 命名空间的取法：service.namespace，其次 k8s.namespace.name；都没有时为空串（不再记成 default，主控另用占位）
func TestServiceNamespaceExpr_Unchanged(t *testing.T) {
	want := "if(ResourceAttributes['service.namespace'] != '', ResourceAttributes['service.namespace'], ResourceAttributes['k8s.namespace.name'])"
	if got := ServiceNamespaceExpr(""); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if got := ServiceNamespaceExpr("t1"); !strings.Contains(got, "t1.ResourceAttributes['service.namespace']") {
		t.Errorf("表别名：%s", got)
	}
}

func TestResourceAttrExprs(t *testing.T) {
	if got, want := EnvExpr(""), "if(ResourceAttributes['deployment.environment.name'] != '', ResourceAttributes['deployment.environment.name'], ResourceAttributes['deployment.environment'])"; got != want {
		t.Errorf("环境：先新后旧\n got %s\nwant %s", got, want)
	}
	if got, want := InstanceExpr(), "if(ResourceAttributes['k8s.pod.name'] != '', ResourceAttributes['k8s.pod.name'], ResourceAttributes['service.instance.id'])"; got != want {
		t.Errorf("实例：Pod 名，没有时 service.instance.id\n got %s\nwant %s", got, want)
	}
	wl := WorkloadRefExpr()
	for _, s := range []string{"'k8s.deployment.name'", "'k8s.statefulset.name'", "'k8s.daemonset.name'", "'Deployment/'", "'StatefulSet/'", "'DaemonSet/'"} {
		if !strings.Contains(wl, s) {
			t.Errorf("工作负载缺 %s：%s", s, wl)
		}
	}
	if strings.Index(wl, "k8s.deployment.name") > strings.Index(wl, "k8s.statefulset.name") {
		t.Errorf("Deployment 先认：%s", wl)
	}
}

// 服务命名空间只有一种取法：主控按「命名空间 + 服务名」拼服务实体键，按服务分组的查询各取各的，
// 同一个服务就会落到不同实体上。取值钉在这里：已有的基线与实体键都建立在这个取法上
func TestServiceNamespaceExpr(t *testing.T) {
	tests := []struct {
		name  string
		alias string
		want  string
	}{
		{
			"单表查询",
			"",
			"if(ResourceAttributes['service.namespace'] != '', ResourceAttributes['service.namespace'], " +
				"ResourceAttributes['k8s.namespace.name'])",
		},
		{
			"JOIN 里带表别名",
			"t1",
			"if(t1.ResourceAttributes['service.namespace'] != '', t1.ResourceAttributes['service.namespace'], " +
				"t1.ResourceAttributes['k8s.namespace.name'])",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ServiceNamespaceExpr(tt.alias); got != tt.want {
				t.Errorf("serviceNamespaceExpr(%q)\n got: %s\nwant: %s", tt.alias, got, tt.want)
			}
		})
	}
}

// 正式这一组：写了 production、prod 的，加上没写环境、命名空间结尾也看不出是别的环境的（没有它，没写环境的服务会从「正式」里消失）
func TestEnvGroupCond(t *testing.T) {
	env, ns := EnvExpr(""), ServiceNamespaceExpr("")
	for _, c := range []struct{ group, want, last string }{
		{"production", "(lower(" + env + ") IN (?, ?, ?, ?) OR (" + env + " = '' AND NOT match(lower(" + ns + "), ?)))", "dev"},
		{"next", "(lower(" + env + ") IN (?) OR (" + env + " = '' AND match(lower(" + ns + "), ?)))", "next"},
		{"jp-blue", "lower(" + env + ") IN (?)", "jp-blue"},
	} {
		cond, args := EnvGroupCond(c.group)
		if cond != c.want {
			t.Errorf("%s：%s\nwant %s", c.group, cond, c.want)
		}
		if last, _ := args[len(args)-1].(string); strings.Count(cond, "?") != len(args) || args[0] != c.group || !strings.Contains(last, c.last) {
			t.Errorf("%s 的参数 %v", c.group, args)
		}
	}
}
