package codechanges

import (
	"slices"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
)

// ReposForService 仓库与服务的对应规则（代码改动与 AI 的「按服务找仓库」都调它）：namespace 下与 service 对应的仓库，
// 依次是登记名与 service 相同的、再是按服务名对应规则（ClusterSnapshot.ResolveService）认到同一个工作负载的——
// 登记的链路名与问的 K8s 名、或反过来都对得上；按顺序去重。workload（「类型/名字」，如 Deployment/web）不为空时
// 按工作负载问：找认到它的登记。snap 为 nil 时只按名字。没有对上时为 nil。
// env 是问的服务的环境（nil = 不分环境）：只看对这个环境算数的登记（RepoService.CoversEnv：不带环境的登记各环境都算），
// 工作负载也按这个环境的服务认
func ReposForService(rows []database.RepoService, snap *cluster.ClusterSnapshot, namespace, service string, env *string, workload string) []string {
	var out []string
	add := func(repo string) {
		if !slices.Contains(out, repo) {
			out = append(out, repo)
		}
	}
	if service != "" {
		for _, r := range rows {
			if r.Namespace == namespace && r.Service == service && r.CoversEnv(env) {
				add(r.Repo)
			}
		}
	}
	if snap == nil {
		return out
	}
	want := workload
	if want == "" {
		want = snap.ResolveServiceEnv(namespace, service, env).WorkloadKey()
	}
	if want == "" {
		return out
	}
	for _, r := range rows {
		if r.Namespace == namespace && r.CoversEnv(env) && snap.ResolveServiceEnv(namespace, r.Service, env).WorkloadKey() == want {
			add(r.Repo)
		}
	}
	return out
}
