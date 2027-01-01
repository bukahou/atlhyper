package sqlpart

import (
	"strings"

	"AtlHyper/model/apm"
	"AtlHyper/model/machine"
)

// ResourceAttrExpr 一个资源属性的取值：先新后旧，第一个非空的（apm.ResourceAttr.From 的 SQL 写法）。
// alias 是 JOIN 里的表别名，单表查询传空串
func ResourceAttrExpr(alias string, a apm.ResourceAttr) string {
	col := "ResourceAttributes"
	if alias != "" {
		col = alias + "." + col
	}
	names := a.Names()
	at := func(n string) string { return col + "[" + SQLString(n) + "]" }
	expr := at(names[len(names)-1])
	for i := len(names) - 2; i >= 0; i-- {
		expr = "if(" + at(names[i]) + " != '', " + at(names[i]) + ", " + expr + ")"
	}
	return expr
}

// ServiceNamespaceExpr 服务所在命名空间的取值表达式：优先 service.namespace，其次 k8s.namespace.name，
// 都没有时为空串（不在 K8s 里的程序；主控的实体键用自己的占位，不与 K8s 的 default 命名空间混）。
// 主控按「命名空间 + 服务名」拼服务实体键，所以凡是按服务分组、结果要对上服务实体的查询（APM 服务、拓扑、按服务的错误日志数）
// 都用本函数，⛔ 不各自内联。
// alias 是 JOIN 里的表别名，单表查询传空串
func ServiceNamespaceExpr(alias string) string {
	byService := ResourceAttrExpr(alias, apm.ResAttrServiceNamespace)
	byPod := ResourceAttrExpr(alias, apm.ResAttrK8sNamespace)
	return "if(" + byService + " != '', " + byService + ", " + byPod + ")"
}

// EnvExpr 服务的环境（deployment.environment.name，旧名 deployment.environment）；没报时为空串（未标环境）
func EnvExpr(alias string) string { return ResourceAttrExpr(alias, apm.ResAttrEnvironment) }

// K8sNamespaceExpr 数据实际来自哪个 K8s 命名空间（K8s 落点；与服务的命名空间是两回事）；没有为空串
func K8sNamespaceExpr(alias string) string { return ResourceAttrExpr(alias, apm.ResAttrK8sNamespace) }

// InstanceExpr 实例：Pod 名，没有时 service.instance.id（不在 K8s 里跑的程序）；都没有为空串
func InstanceExpr() string {
	pod, inst := ResourceAttrExpr("", apm.ResAttrK8sPod), ResourceAttrExpr("", apm.ResAttrServiceInstance)
	return "if(" + pod + " != '', " + pod + ", " + inst + ")"
}

// OutsideLast 列得有限的地方，外面的服务排在集群自己的后面：它们的名字与接口是机器上的应用随便写的，写得再多也不能把集群的挤出去。
// namespace 是查询里命名空间那一列的名字
func OutsideLast(namespace string) string {
	return "startsWith(" + namespace + ", " + SQLString(machine.OutsideNamespace) + ")"
}

// WorkloadRefExpr 资源属性标的工作负载「种类/名字」（按 apm.K8sWorkloadAttrs 的顺序认第一个非空的）；
// 两项拼成一个值取，保证出自同一行（apm.SplitWorkloadRef 拆）。都没标时为空串
func WorkloadRefExpr() string {
	parts := make([]string, 0, 2*len(apm.K8sWorkloadAttrs)+1)
	for _, w := range apm.K8sWorkloadAttrs {
		v := ResourceAttrExpr("", w.Attr)
		parts = append(parts, v+" != ''", "concat("+SQLString(w.Kind+apm.WorkloadRefSep)+", "+v+")")
	}
	return "multiIf(" + strings.Join(append(parts, "''"), ", ") + ")"
}

// ScopeConds 只要这个范围里的（apm.ServiceScope.Matches 的查询写法）：命名空间为空 = 不分命名空间；
// Env 为 nil = 不分环境（全部），指向空串 = 只要没报环境的
func ScopeConds(scope apm.ServiceScope) ([]string, []any) {
	var conds []string
	var args []any
	if scope.Namespace != "" {
		conds = append(conds, ServiceNamespaceExpr("")+" = ?")
		args = append(args, scope.Namespace)
	}
	if scope.Env != nil {
		conds = append(conds, EnvExpr("")+" = ?")
		args = append(args, *scope.Env)
	}
	if scope.EnvGroup != "" {
		cond, condArgs := EnvGroupCond(scope.EnvGroup)
		conds = append(conds, cond)
		args = append(args, condArgs...)
	}
	return conds, args
}

// EnvGroupCond 只要这一组环境的，判法与 apm.EnvGroupOf 同一份（apm.EnvGroupPatternOf）
func EnvGroupCond(group string) (string, []any) {
	p := apm.EnvGroupPatternOf(group)
	args := make([]any, 0, len(p.Names)+1)
	for _, n := range p.Names {
		args = append(args, n)
	}
	named := "lower(" + EnvExpr("") + ") IN (" + strings.TrimSuffix(strings.Repeat("?, ", len(p.Names)), ", ") + ")"
	if p.Unlabeled == "" {
		return named, args
	}
	not := ""
	if p.Negate {
		not = "NOT "
	}
	return "(" + named + " OR (" + EnvExpr("") + " = '' AND " + not + "match(lower(" + ServiceNamespaceExpr("") + "), ?)))", append(args, p.Unlabeled)
}
