package codelocate

import (
	"context"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
)

// RepoChoice 代码改动、AI 用的仓库与线上提交
type RepoChoice struct {
	// Repo owner/name（只给 GitHub 上的）；没有为空串
	Repo string
	// Revision 线上的提交（认到的 Pod 都跑同一个时才给；滚动发布中、认不出时为空）；RevisionBasis 依据
	Revision, RevisionBasis string
}

// RepoForService 按服务问：env 为 nil 时不分环境（这个服务的各环境里第一个认得出仓库的）；
// 名字是 K8s Service 名、链路里没有这个名字时，认到同一个工作负载的链路服务也算
func (l *Locator) RepoForService(ctx context.Context, clusterID, namespace, name string, env *string) (RepoChoice, error) {
	in, err := l.inputs(ctx, clusterID)
	if err != nil {
		return RepoChoice{}, err
	}
	var ids []ServiceID
	for _, id := range in.ids {
		if id.Namespace == namespace && id.Name == name && (env == nil || id.Environment == *env) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 && in.snap != nil {
		if want := landingOf(in, namespace, name, env); want != "" {
			for _, id := range in.ids {
				if id.Namespace == namespace && landingOf(in, id.Namespace, id.Name, &id.Environment) == want {
					ids = append(ids, id)
				}
			}
		}
	}
	return l.firstRepo(in, ids), nil
}

// RepoForWorkload 按工作负载问（实体键 K8s命名空间/类型小写/名字）：按服务名对应规则落在这个工作负载上的服务里第一个认得出仓库的
// （⛔ 不拿工作负载的 K8s 命名空间去比服务命名空间）
func (l *Locator) RepoForWorkload(ctx context.Context, clusterID, workload string) (RepoChoice, error) {
	in, err := l.inputs(ctx, clusterID)
	if err != nil || in.snap == nil || workload == "" {
		return RepoChoice{}, err
	}
	var ids []ServiceID
	for _, id := range in.ids {
		if landingOf(in, id.Namespace, id.Name, &id.Environment) == workload {
			ids = append(ids, id)
		}
	}
	return l.firstRepo(in, ids), nil
}

func (l *Locator) firstRepo(in *inputs, ids []ServiceID) RepoChoice {
	sort.Slice(ids, func(i, j int) bool { return lessID(ids[i], ids[j]) })
	for _, id := range ids {
		v := l.compute(in, id).view
		if v.Repo == "" {
			continue
		}
		out := RepoChoice{Repo: v.Repo}
		if len(v.Live.Revisions) == 1 {
			out.Revision, out.RevisionBasis = v.Live.Revisions[0].Revision, v.Live.Revisions[0].Basis
		}
		return out
	}
	return RepoChoice{}
}

// landingOf 服务按对应规则认到的工作负载的实体键（落点的 K8s命名空间/类型小写/名字）；认不出为空串
func landingOf(in *inputs, namespace, name string, env *string) string {
	t := serviceresolve.Of(in.snap).ResolveServiceEnv(namespace, name, env)
	if t.Workload == "" {
		return ""
	}
	return aiops.EntityKey(t.K8sNamespace, strings.ToLower(t.Kind), t.Workload)
}
