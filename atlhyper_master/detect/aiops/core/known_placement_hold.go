package core

import (
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// 闲下来的服务按主控记下的 K8s 落点认（ClusterSnapshot 读见过的服务环境里的 K8s 命名空间）之后，服务命名空间与 K8s 命名空间
// 不同的服务闲着时，K8s Service 的实体也并到链路服务上。这之前 K8s Service 在自己的键上开的、还没结束的事件怎么接着走：
//   - 只因读了记下的落点才并上（或并到别处、不再并）的 K8s Service，它按不读记下的落点时的实体键在状态机里还有没结束的事件
//     （警告、事件中、恢复观察）时，这一轮照不读记下的落点时那样并：事件照旧在原来的键上走（计时、升级、复发、恢复都不变，主体不换）；
//   - 那起事件结束之后照新的规则并。
//
// 只看状态机：主控重启后从库里恢复的条目同样生效。不读记下的落点时本来就有的合并不动
func holdKnownPlacementMerges(clusterID string, snap *cluster.ClusterSnapshot, names aiops.ServiceEntityNames, sm openIncidents) aiops.ServiceEntityNames {
	if sm == nil || snap == nil || snap.OTel == nil || len(sm.OpenSubjects(clusterID)) == 0 {
		return names
	}
	before := aiops.ServiceEntityNames(serviceresolve.Of(snap).TracedServiceNamesWithoutKnownPlacement())
	changed := map[string]bool{}
	for k, id := range names {
		if prev, ok := before[k]; !ok || prev != id {
			changed[k] = true
		}
	}
	for k := range before {
		if _, ok := names[k]; !ok {
			changed[k] = true
		}
	}
	if len(changed) == 0 {
		return names
	}
	keys := aiops.ServiceKeyIndexOf(snap.OTel)
	var out aiops.ServiceEntityNames
	for k := range changed {
		ns, name, ok := strings.Cut(k, "/")
		if !ok {
			continue
		}
		prevKey := keys.K8sServiceKey(before, ns, name)
		if prevKey == keys.K8sServiceKey(names, ns, name) || sm.OpenIncidentOf(clusterID, prevKey) == "" {
			continue
		}
		if out == nil {
			out = make(aiops.ServiceEntityNames, len(names))
			for nk, id := range names {
				out[nk] = id
			}
		}
		if prev, ok := before[k]; ok {
			out[k] = prev
		} else {
			delete(out, k)
		}
	}
	if out == nil {
		return names
	}
	return out
}
