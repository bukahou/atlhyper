package tools

import (
	"fmt"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// query_slo 的 domain 按哪个入口：域名；后端服务键；命名空间/名字；事件主体的写法 命名空间/ingress/名字；只有名字。
// 名字认后端 K8s Service 的名字，也认路由对象（HTTPRoute / Ingress）的名字。
// 三种结果分开（G5）：对上了（一个服务可能服务好几个域名，都给）、只有名字且不止一个命名空间里有（给候选）、没对上（查不到）。

// sloCandidate 只给名字、集群里不止一个时的一个候选
type sloCandidate struct {
	Domain  string `json:"domain"`
	Backend string `json:"backend"` // 命名空间/服务名
	Route   string `json:"route,omitempty"`
}

type sloPick struct {
	domains      []*model.DomainSLOResponseV2
	resolvedFrom string // 不是按域名对上时：给的写法
	ambiguous    bool
	candidates   []sloCandidate
}

// pickSLODomains want 为空时是全部入口
func pickSLODomains(all []model.DomainSLOResponseV2, want string) (sloPick, error) {
	var out sloPick
	if want == "" {
		for i := range all {
			out.domains = append(out.domains, &all[i])
		}
		return out, nil
	}
	for i := range all {
		if strings.EqualFold(all[i].Domain, want) {
			out.domains = append(out.domains, &all[i])
		}
	}
	if len(out.domains) > 0 {
		return out, nil
	}

	namespace, name := backendQuery(want)
	namespaces := map[string]bool{}
	for i := range all {
		matched := false
		for _, s := range all[i].Services {
			if !backendMatches(s, want, namespace, name) {
				continue
			}
			matched = true
			namespaces[s.Namespace] = true
			out.candidates = append(out.candidates, sloCandidate{Domain: all[i].Domain, Backend: s.Namespace + "/" + s.ServiceName, Route: s.IngressName})
		}
		if matched {
			out.domains = append(out.domains, &all[i])
		}
	}
	switch {
	case len(out.domains) == 0:
		return sloPick{}, fmt.Errorf("%w：没有对外入口对得上 %q（可以写域名、命名空间/服务名，或事件主体的写法 命名空间/ingress/名字；不填 domain 列出全部入口）", toolkit.ErrNotFound, want)
	case namespace == "" && len(namespaces) > 1:
		return sloPick{ambiguous: true, candidates: out.candidates}, nil
	}
	out.candidates, out.resolvedFrom = nil, want
	return out, nil
}

// backendQuery 给的写法里的命名空间与名字：实体键「命名空间/类型/名字」、「命名空间/名字」、只有名字（命名空间为空）
func backendQuery(want string) (namespace, name string) {
	if ns, kind, n := aiops.SplitEntityKey(want); kind != "" {
		return ns, n
	}
	if ns, n, ok := strings.Cut(want, "/"); ok {
		return ns, n
	}
	return "", want
}

// backendMatches 一个后端对不对得上：服务键原样相等，或命名空间（给了时）相同且名字是 K8s Service 名或路由对象名
func backendMatches(s model.ServiceSLO, want, namespace, name string) bool {
	if s.ServiceKey == want {
		return true
	}
	if name == "" || (namespace != "" && s.Namespace != namespace) {
		return false
	}
	return slices.Contains([]string{s.ServiceName, s.IngressName}, name)
}
