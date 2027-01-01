// atlhyper_master_v2/aiops/helpers.go
// AIOps 工具函数
package aiops

import (
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"strings"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/slo"
)

// EntityRef 指向某个集群里的某个实体。
//
// 实体键（namespace/type/name）只在一个集群内唯一；跨集群保存的状态（基线、状态机条目）
// 必须用 EntityRef 做键，否则两个集群的同名实体会共用同一份状态。
type EntityRef struct {
	ClusterID string
	EntityKey string
}

// EntityKey 生成实体唯一标识
// 格式: "namespace/type/name"
// 示例:
//
//	"default/pod/api-server-abc-123"
//	"default/service/api-server"
//	"_cluster/node/worker-3"
func EntityKey(namespace, entityType, name string) string {
	if namespace == "" {
		namespace = ClusterScope
		if serviceScoped[entityType] {
			namespace = NoNamespace
		}
	}
	return namespace + "/" + entityType + "/" + name
}

// serviceScoped 按链路服务成的实体类型：没有命名空间（不报 service.namespace、也不在 K8s 里）时用 NoNamespace 占位
var serviceScoped = map[string]bool{"service": true, "runtime": true, "logs": true}

// ServiceEntityNames K8s Service（键「K8s 命名空间/名字」）→ 它的服务实体是链路里的哪个服务（命名空间，服务名，环境），
// 只含与 K8s Service 的命名空间或名字不同的；由 serviceresolve.Resolver.TracedServiceNames 给出（按 K8s 落点反查）。
// nil 或空表示不合并：每个 K8s Service 按自己的命名空间与名字成实体
type ServiceEntityNames map[string]serviceresolve.TracedIdentity

// IdentityOf 这个 K8s Service 的服务实体是谁：并到链路服务上的给那个服务，否则就是它自己（命名空间、名字，环境不知道）
func (n ServiceEntityNames) IdentityOf(k8sNamespace, k8sService string) ServiceID {
	if id, ok := n[k8sNamespace+"/"+k8sService]; ok {
		return ServiceID{Namespace: id.Namespace, Name: id.Name, Env: id.Env}
	}
	return ServiceID{Namespace: k8sNamespace, Name: k8sService}
}

// ClusterScope 集群级对象（节点等）在实体键里占命名空间位置的占位
const ClusterScope = "_cluster"

// NoNamespace 没有命名空间的服务（不报 service.namespace、也不在 K8s 里）在实体键里占命名空间位置的占位；
// 以前这样的服务记成 default（legacyNoNamespace），旧键当别名读（ServiceKeyAliases）
const NoNamespace = "_none"

// legacyNoNamespace 没有命名空间的服务以前记成的命名空间
const legacyNoNamespace = "default"

// IngressEntityKey 入口（SLO）实体的键：按入口指标的服务标识（model_v3/slo.ServiceKey，"namespace/service"）
// 落在该服务的命名空间里，名称取服务名，与依赖图里 routes_to 的那一端对得上。
// ⛔ 不把整个服务标识塞进名称位置：标识里本身带斜杠，拆键时会拆错。
func IngressEntityKey(serviceKey string) string {
	ns, svc := slo.SplitServiceKey(serviceKey)
	return EntityKey(ns, "ingress", svc)
}

// SplitEntityKey 把实体键或主体键拆成命名空间、类型、名称。
// 集群级对象的命名空间返回空串；格式认不出时类型为空、名称为整个键。
// 服务实体的名称是服务名本身（键里带的环境不在名称里，要环境用 ParseServiceKey）
func SplitEntityKey(key string) (namespace, entityType, name string) {
	parts := strings.SplitN(key, "/", 3)
	if len(parts) != 3 {
		return "", "", key
	}
	namespace, entityType, name = parts[0], parts[1], parts[2]
	if namespace == ClusterScope || namespace == NoNamespace {
		namespace = ""
	}
	if entityType == "service" {
		name, _ = apm.DecodeServiceName(name)
	}
	return namespace, entityType, name
}
