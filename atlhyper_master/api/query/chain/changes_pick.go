package chain

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// 一次发布与事件主体有多近（「先看这次发布」点名哪一次用）
const (
	closenessOwn       = iota // 事件主体自己的对象（SubjectKeys）
	closenessRelated          // 与事件有关的别的对象（故障链里成员的属主等，RelatedKeys）
	closenessNamespace        // 只是在源头的命名空间里
)

// deployCandidate 源头开始前 beforeStart 之内的一次发布
type deployCandidate struct {
	item      *model.ChangeItem
	at        time.Time
	closeness int
}

func closenessOf(key string, related, own map[string]bool) int {
	switch {
	case own[key]:
		return closenessOwn
	case related[key]:
		return closenessRelated
	}
	return closenessNamespace
}

// pickDeployBeforeOnset「先看这次发布」点名的那一次。候选是源头命名空间里的发布，加上事件主体自己的（主体落在别的 K8s 命名空间时）；
// 候选里有事件主体（或它成员的属主）自己的发布时只在这些里挑；
// 取最近的一次，同一时刻几条时取与主体最近的，再按对象键定序（一次同步常带出同一秒的十几条发布）。没有候选为 nil
func pickDeployBeforeOnset(candidates []deployCandidate) *deployCandidate {
	limit := closenessNamespace
	for _, d := range candidates {
		limit = min(limit, d.closeness)
	}
	if limit < closenessNamespace {
		limit = closenessRelated
	}
	var best *deployCandidate
	for i := range candidates {
		d := &candidates[i]
		if d.closeness > limit {
			continue
		}
		if best == nil || d.at.After(best.at) || d.at.Equal(best.at) && (d.closeness < best.closeness || d.closeness == best.closeness && d.item.Entity.Key < best.item.Entity.Key) {
			best = d
		}
	}
	return best
}

// SubjectKeys 事件主体自己的对象（变更对象键）：主体本身；服务按服务名对应规则认到的工作负载（在落点的 K8s 命名空间里）；
// Pod 加上它的属主链。没有快照时只有主体本身
func SubjectKeys(subject string, snap *cluster.ClusterSnapshot) map[string]bool {
	out := map[string]bool{}
	if subject == "" {
		return out
	}
	out[subject] = true
	if snap == nil {
		return out
	}
	if id, ok := aiops.ParseServiceKey(subject); ok {
		if t := resolveService(snap, id.Namespace, id.Name, id.Env); t.Workload != "" {
			out[aiops.EntityKey(t.K8sNamespace, strings.ToLower(t.Kind), t.Workload)] = true
		}
		return out
	}
	if ns, kind, name := aiops.SplitEntityKey(subject); kind == "pod" {
		if scope, ok := changes.PodScopeOf(snap, ns, name); ok {
			for _, k := range scope.Keys {
				out[k] = true
			}
		}
	}
	return out
}

// RootNamespace 源头的发布在哪个 K8s 命名空间里找：服务按服务名对应规则认到的落点（与服务的命名空间是两回事）；
// 认不出、或不是服务时取实体键里的命名空间
func RootNamespace(rootCause string, snap *cluster.ClusterSnapshot) string {
	if id, ok := aiops.ParseServiceKey(rootCause); ok && snap != nil {
		if t := resolveService(snap, id.Namespace, id.Name, id.Env); t.K8sNamespace != "" {
			return t.K8sNamespace
		}
	}
	ns, _, _ := aiops.SplitEntityKey(rootCause)
	return ns
}

// resolveService 按服务名对应规则认（env 为空 = 没报环境，不分环境认）
func resolveService(snap *cluster.ClusterSnapshot, namespace, name, env string) serviceresolve.ServiceTarget {
	var e *string
	if env != "" {
		e = &env
	}
	return serviceresolve.Of(snap).ResolveServiceEnv(namespace, name, e)
}
