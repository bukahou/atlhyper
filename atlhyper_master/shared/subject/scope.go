package subject

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// Scope 人设的一段时间盖住哪些对象（静默、维护时段共用）：三项都要满足，空 = 不限
type Scope struct {
	ClusterID, Namespace, Subject string
}

// Covers 逐字比较：主体是精确匹配，不是前缀；填的是不带环境的服务键时，盖住这个服务的各环境。
// 没有命名空间与主体的对象（整个集群失联）只有不限定这两项的范围才盖得住 —— 维护某个命名空间不该把它一并盖掉
func (s Scope) Covers(clusterID, namespace, subject string) bool {
	return (s.ClusterID == "" || s.ClusterID == clusterID) &&
		(s.Namespace == "" || s.Namespace == namespace) &&
		(s.Subject == "" || s.Subject == subject || slices.Contains(aiops.ServiceKeyAliases(subject), s.Subject))
}
