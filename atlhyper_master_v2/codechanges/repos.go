package codechanges

import (
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// ReposForService 仓库与服务的对应规则（代码改动与 AI 的「按服务找仓库」都调它）：服务命名空间 namespace 下与 service 对应的仓库，
// 依次是登记名与 service 相同的、再是按服务名对应规则（serviceresolve.Resolver.ResolveServiceEnv）认到同一个工作负载的——
// 登记的链路名与问的 K8s 名、或反过来都对得上；按顺序去重。snap 为 nil 时只按名字。没有对上时为 nil。
// env 是问的服务的环境（nil = 不分环境）：只看对这个环境算数的登记（RepoService.CoversEnv：不带环境的登记各环境都算），
// 工作负载也按这个环境的服务认
func ReposForService(rows []database.RepoService, snap *cluster.ClusterSnapshot, namespace, service string, env *string) []string {
	var out []string
	for _, r := range rows {
		if r.Namespace == namespace && r.Service == service && r.CoversEnv(env) {
			out = appendRepo(out, r.Repo)
		}
	}
	if snap == nil {
		return out
	}
	want := landingKey(snap, namespace, service, env)
	if want == "" {
		return out
	}
	for _, r := range rows {
		if r.Namespace == namespace && r.CoversEnv(env) && landingKey(snap, namespace, r.Service, env) == want {
			out = appendRepo(out, r.Repo)
		}
	}
	return out
}

// ReposForWorkload 按工作负载问（实体键 K8s命名空间/类型/名字，变更时间线与故障链的发布给它）时对应的仓库：
// 登记写的是服务的身份（服务命名空间、服务名、环境），按服务名对应规则认到的落点正是这个工作负载的登记才算（按登记顺序去重）。
// 服务命名空间与工作负载所在的 K8s 命名空间可以不同，⛔ 不拿工作负载的 K8s 命名空间去比登记里的服务命名空间。
// snap 为 nil 时认不出落点，为 nil
func ReposForWorkload(rows []database.RepoService, snap *cluster.ClusterSnapshot, workload string) []string {
	if snap == nil || workload == "" {
		return nil
	}
	var out []string
	for _, r := range rows {
		// 带环境的登记按那个环境的服务认落点，不带的不分环境
		if landingKey(snap, r.Namespace, r.Service, r.Env) == workload {
			out = appendRepo(out, r.Repo)
		}
	}
	return out
}

// landingKey 服务按服务名对应规则认到的工作负载的实体键（落点的 K8s 命名空间/类型/名字）；认不出为空串
func landingKey(snap *cluster.ClusterSnapshot, namespace, service string, env *string) string {
	t := serviceresolve.Of(snap).ResolveServiceEnv(namespace, service, env)
	if t.Workload == "" {
		return ""
	}
	return aiops.EntityKey(t.K8sNamespace, strings.ToLower(t.Kind), t.Workload)
}

func appendRepo(out []string, repo string) []string {
	if slices.Contains(out, repo) {
		return out
	}
	return append(out, repo)
}
