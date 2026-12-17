package aiops

import (
	"slices"
	"strings"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// ServiceID 一个服务实体是谁：（命名空间，服务名，环境）。环境为空 = 没报环境（或旧版 Agent），
// 这时实体键与环境进键之前逐字相同
type ServiceID struct {
	Namespace string
	Name      string
	Env       string
}

// Key 服务实体键：「命名空间/service/名字段」，名字段见 apm.EncodeServiceName（环境进名字段，不进类型位）
func (id ServiceID) Key() string {
	return EntityKey(id.Namespace, "service", apm.EncodeServiceName(id.Name, id.Env))
}

// LegacyKey 环境进键之前这个服务用的键：去掉环境；没有命名空间的服务那时记成 default。读那之前记下的历史时当别名一起查
func (id ServiceID) LegacyKey() string {
	ns := id.Namespace
	if ns == "" {
		ns = legacyNoNamespace
	}
	return EntityKey(ns, "service", id.Name)
}

// ServiceNamespaceMatches 按（命名空间，服务名）记下的东西（告警条件的目标等）认不认这个服务的命名空间：相同，
// 或记的是 default 而服务没有命名空间（以前这样的服务记成 default）
func ServiceNamespaceMatches(recorded, namespace string) bool {
	return recorded == namespace || recorded == legacyNoNamespace && namespace == ""
}

// ServiceKey 服务实体键的简写：ServiceID{namespace, name, env}.Key()
func ServiceKey(namespace, name, env string) string {
	return ServiceID{Namespace: namespace, Name: name, Env: env}.Key()
}

// ParseServiceKey 拆服务实体键；不是服务实体键时 ok = false
func ParseServiceKey(key string) (id ServiceID, ok bool) {
	parts := strings.SplitN(key, "/", 3)
	if len(parts) != 3 || parts[1] != "service" {
		return ServiceID{}, false
	}
	ns := parts[0]
	if ns == ClusterScope || ns == NoNamespace {
		ns = ""
	}
	name, env := apm.DecodeServiceName(parts[2])
	return ServiceID{Namespace: ns, Name: name, Env: env}, true
}

// EntityLabel 实体键显示用的名字与环境：服务实体给服务名与环境（键里的名字段解码；没报环境为空串），
// 其余给 SplitEntityKey 的名称、环境为空串。页面不自己拆键（大后端小前端）
func EntityLabel(key string) (name, env string) {
	if id, ok := ParseServiceKey(key); ok {
		return id.Name, id.Env
	}
	_, _, name = SplitEntityKey(key)
	return name, ""
}

// ServiceKeyAliases 读历史时这个键要一起查的键：服务实体键带环境时加上去掉环境的键；没有命名空间的服务再加记成 default 的旧键
// （LegacyKey）；其余原样一个
func ServiceKeyAliases(key string) []string {
	id, ok := ParseServiceKey(key)
	if !ok {
		return []string{key}
	}
	out := []string{key}
	for _, k := range []string{ServiceID{Namespace: id.Namespace, Name: id.Name}.Key(), id.LegacyKey()} {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// ServiceKeyIndex 这一轮各（命名空间，服务名）有哪些环境，供只知道命名空间与服务名的来源（日志、旧版 Agent 的拓扑、
// K8s Service、入口）认到带环境的实体键
type ServiceKeyIndex struct {
	envs map[[2]string][]string
	// k8sNs（命名空间，服务名，环境）→ 数据自己带的 K8s 命名空间（旧版 Agent 不带时为空）
	k8sNs map[ServiceID]string
}

// NewServiceKeyIndex 按服务清单的行建索引
func NewServiceKeyIndex(services []apm.APMService) *ServiceKeyIndex {
	idx := &ServiceKeyIndex{envs: map[[2]string][]string{}, k8sNs: map[ServiceID]string{}}
	for i := range services {
		s := &services[i]
		idx.Add(s.Namespace, s.Name, s.Environment, s.K8sNamespace)
	}
	return idx
}

// ServiceKeyIndexOf 这一轮快照的索引：服务清单的行；这一轮不在服务清单里的（闲下来的）按主控记下的（KnownServiceEnvs）
// 与每分钟曲线补上，实体键不随有没有请求来回变。otel 为 nil 时为空索引
func ServiceKeyIndexOf(otel *cluster.OTelSnapshot) *ServiceKeyIndex {
	if otel == nil {
		return NewServiceKeyIndex(nil)
	}
	idx := NewServiceKeyIndex(otel.APMServices)
	listed := make(map[[2]string]bool, len(otel.APMServices))
	for i := range otel.APMServices {
		listed[[2]string{otel.APMServices[i].Namespace, otel.APMServices[i].Name}] = true
	}
	for _, k := range otel.KnownServiceEnvs {
		if !listed[[2]string{k.Namespace, k.Name}] {
			idx.Add(k.Namespace, k.Name, k.Environment, k.K8sNamespace)
		}
	}
	if len(otel.KnownServiceEnvs) == 0 { // 主控没补（测试、旧路径）时按最近一小时的每分钟曲线
		for i := range otel.APMTimeSeries {
			ts := &otel.APMTimeSeries[i]
			if !listed[[2]string{ts.Namespace, ts.ServiceName}] && len(ts.Points) > 0 {
				idx.Add(ts.Namespace, ts.ServiceName, ts.Environment, "")
			}
		}
	}
	return idx
}

// Add 记一个（命名空间，服务名，环境）；重复的不重复记
func (idx *ServiceKeyIndex) Add(namespace, name, env, k8sNamespace string) {
	if idx == nil || name == "" {
		return
	}
	k := [2]string{namespace, name}
	id := ServiceID{Namespace: namespace, Name: name, Env: env}
	if _, seen := idx.k8sNs[id]; !seen {
		idx.envs[k] = append(idx.envs[k], env)
	}
	if k8sNamespace != "" || idx.k8sNs[id] == "" {
		idx.k8sNs[id] = k8sNamespace
	}
}

// Envs 这个（命名空间，服务名）这一轮有哪些环境（按加入的先后）
func (idx *ServiceKeyIndex) Envs(namespace, name string) []string {
	if idx == nil {
		return nil
	}
	return idx.envs[[2]string{namespace, name}]
}

// Resolve 只知道命名空间与服务名时认哪个服务：这一轮只有一个环境就是它；一个都没有、或有几个环境认不准时环境为空
// （与环境进键之前一样，按命名空间与服务名一个实体）
func (idx *ServiceKeyIndex) Resolve(namespace, name string) ServiceID {
	id := ServiceID{Namespace: namespace, Name: name}
	if envs := idx.Envs(namespace, name); len(envs) == 1 {
		id.Env = envs[0]
	}
	return id
}

// ResolveAt 同 Resolve，但几个环境时按 K8s 落点认：只有一个环境的数据带的 K8s 命名空间是 k8sNamespace 时就是它
func (idx *ServiceKeyIndex) ResolveAt(namespace, name, k8sNamespace string) ServiceID {
	envs := idx.Envs(namespace, name)
	if len(envs) <= 1 || k8sNamespace == "" {
		return idx.Resolve(namespace, name)
	}
	match := ""
	n := 0
	for _, env := range envs {
		if idx.k8sNs[ServiceID{Namespace: namespace, Name: name, Env: env}] == k8sNamespace {
			match = env
			n++
		}
	}
	id := ServiceID{Namespace: namespace, Name: name}
	if n == 1 {
		id.Env = match
	}
	return id
}

// ResolveReported 来源自己带了环境（新版 Agent 的日志等）时就用它；没带（应用没报、或旧版 Agent）时按 Resolve 认
func (idx *ServiceKeyIndex) ResolveReported(namespace, name, env string) ServiceID {
	if env != "" {
		return ServiceID{Namespace: namespace, Name: name, Env: env}
	}
	return idx.Resolve(namespace, name)
}

// Key Resolve 认到的实体键
func (idx *ServiceKeyIndex) Key(namespace, name string) string {
	return idx.Resolve(namespace, name).Key()
}

// K8sServiceKey K8s Service（K8s 命名空间、名字）的服务实体键：按 names 换成它并到的链路服务（按 K8s 落点反查，
// 服务的命名空间可以与 K8s 命名空间不同）；反查认出了环境就用它，否则按这一轮这个服务的环境认（几个环境时按 K8s 落点认，
// 认不准时不带环境）
func (idx *ServiceKeyIndex) K8sServiceKey(names ServiceEntityNames, k8sNamespace, k8sService string) string {
	id := names.IdentityOf(k8sNamespace, k8sService)
	if id.Env != "" {
		return id.Key()
	}
	return idx.ResolveAt(id.Namespace, id.Name, k8sNamespace).Key()
}

// ServiceNodeIDSet 一组服务实体在拓扑 / 调用边里的节点 Id（apm.ServiceNodeID），用来认边的哪一端是它们。
// 不带环境的键（环境进键之前开的事件的成员、旧版 Agent）认这个命名空间与服务名的所有环境
type ServiceNodeIDSet map[string]bool

// AddKey 加一个服务实体键；不是服务实体键的不加
func (s ServiceNodeIDSet) AddKey(entityKey string) {
	if id, ok := ParseServiceKey(entityKey); ok {
		s[apm.ServiceNodeID(id.Namespace, id.Name, id.Env)] = true
	}
}

// Has 节点 Id 是不是其中之一（不带环境的成员认所有环境）
func (s ServiceNodeIDSet) Has(nodeID string) bool {
	if s[nodeID] {
		return true
	}
	ns, seg, ok := strings.Cut(nodeID, "/")
	if !ok {
		return false
	}
	name, env := apm.DecodeServiceName(seg)
	return env != "" && s[apm.ServiceNodeID(ns, name, "")]
}
