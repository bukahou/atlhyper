package serviceidentity

import (
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// EnvIndex 一个对象属于哪一组环境：服务按它自己的，别的 K8s 对象按同一个命名空间里的服务写的，都说不出来时看命名空间的结尾
type EnvIndex struct {
	byService      map[[2]string]string
	byK8sNamespace map[string]string
}

// ambiguous 几组环境都有，说不准是哪一组
const ambiguous = "\x00"

// NewEnvIndex 按见过的服务建索引
func NewEnvIndex(seen []Seen) EnvIndex {
	x := EnvIndex{byService: map[[2]string]string{}, byK8sNamespace: map[string]string{}}
	for _, s := range seen {
		g := groupOf(s)
		note(x.byService, [2]string{s.Namespace, s.Name}, g)
		if s.K8sNamespace != "" {
			note(x.byK8sNamespace, s.K8sNamespace, g)
		}
	}
	return x
}

func note[K comparable](m map[K]string, k K, group string) {
	if had, ok := m[k]; ok && had != group {
		group = ambiguous
	}
	m[k] = group
}

// OfEntity 实体键（aiops.EntityKey）属于哪一组；节点、外面的机器这类不分环境的是空串
func (x EnvIndex) OfEntity(key string) string {
	if id, ok := aiops.ParseServiceKey(key); ok && id.Env != "" {
		return apm.EnvGroupOf(id.Namespace, id.Env)
	}
	namespace, kind, name := aiops.SplitEntityKey(key)
	if namespace == "" || namespace == aiops.ClusterScope {
		return ""
	}
	if g := x.byService[[2]string{namespace, name}]; kind == "service" && g != "" && g != ambiguous {
		return g
	}
	if g := x.byK8sNamespace[namespace]; g != "" && g != ambiguous {
		return g
	}
	return apm.EnvGroupOf(namespace, "")
}

// OfIncident 一起事件属于哪一组：源头是服务的按服务，否则按出事的对象
func (x EnvIndex) OfIncident(inc *aiops.Incident) string {
	if _, ok := aiops.ParseServiceKey(inc.RootCause); ok || inc.Subject == "" {
		return x.OfEntity(inc.RootCause)
	}
	return x.OfEntity(inc.Subject)
}

// OfHosts 每个对外域名属于哪一组：按它转给的第一个后端服务
func (x EnvIndex) OfHosts(routes []cluster.HostRoute) map[string]string {
	out := map[string]string{}
	for _, r := range routes {
		for _, backend := range r.Backends {
			if namespace, name, ok := strings.Cut(backend, "/"); ok && out[r.Host] == "" {
				out[r.Host] = x.OfEntity(aiops.EntityKey(namespace, "service", name))
			}
		}
	}
	return out
}
