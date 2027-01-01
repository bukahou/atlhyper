package apm

import "strings"

// resource_semconv.go 资源属性（ResourceAttributes）的现行名字与旧名字：服务的身份、环境、K8s 落点、实例。
//
// 与 semconv.go 的链路段属性同一种做法：先认新名字，没有再依次认旧名字。Agent 的 SQL（query.resourceAttrExpr）
// 与 Go 一侧（From）都只经这里取，⛔ 不在别处另写这些属性名的字面量；约定再改名时只改这一处。

// ResourceAttr 一个资源属性的现行名字与旧名字（与 SpanAttr 同形；分成两个类型，免得把资源属性当段属性去取）
type ResourceAttr struct{ SpanAttr }

func resourceAttr(name string, legacy ...string) ResourceAttr {
	return ResourceAttr{SpanAttr{Name: name, Legacy: legacy}}
}

// 资源属性
var (
	// ResAttrEnvironment 环境：约定 1.27 起由 deployment.environment 改名为 deployment.environment.name。
	// 取值原样（不做别名归一）；都没报时为空串 =「未标环境」，⛔ 不从命名空间推
	ResAttrEnvironment = resourceAttr("deployment.environment.name", "deployment.environment")
	// ResAttrServiceName 服务名。ClickHouse 里是 ServiceName 列、不从 ResourceAttributes 取，所以不在 ResourceAttrs 里
	ResAttrServiceName = resourceAttr("service.name")
	// ResAttrServiceNamespace 服务的命名空间（服务身份的一部分，与 K8s 命名空间是两回事）
	ResAttrServiceNamespace = resourceAttr("service.namespace")
	ResAttrServiceVersion   = resourceAttr("service.version")
	// ResAttrServiceInstance 实例：不在 K8s 里跑、没有 Pod 名时按它分实例
	ResAttrServiceInstance = resourceAttr("service.instance.id")

	// K8s 落点（采集器的 k8sattributes 打的；名字没有改过，集中定义）
	ResAttrK8sCluster     = resourceAttr("k8s.cluster.name")
	ResAttrK8sNamespace   = resourceAttr("k8s.namespace.name")
	ResAttrK8sPod         = resourceAttr("k8s.pod.name")
	ResAttrK8sNode        = resourceAttr("k8s.node.name")
	ResAttrK8sDeployment  = resourceAttr("k8s.deployment.name")
	ResAttrK8sStatefulSet = resourceAttr("k8s.statefulset.name")
	ResAttrK8sDaemonSet   = resourceAttr("k8s.daemonset.name")

	// ResAttrContainerImageTag 容器镜像的标签（采集器的 k8sattributes 取，没报 service.version 时采集器拿它补）。
	// 接入体检按它认版本是不是与镜像标签相同（采集器补的）
	ResAttrContainerImageTag = resourceAttr("container.image.tag")
	// ResAttrK8sContainer 数据来自 Pod 里的哪个容器（采集器的 k8sattributes 或 OTel Operator 打的）：认线上提交时按它选容器
	ResAttrK8sContainer = resourceAttr("k8s.container.name")

	// ResAttrHostName、ResAttrHostID 在哪台机器上。⛔ 只有外面的机器上的服务（machine.IsOutside）的才作数，是我们按令牌写的；
	// 集群里的应用也会写，写的是节点或 Pod
	ResAttrHostName = resourceAttr("host.name")
	ResAttrHostID   = resourceAttr("host.id")

	// 代码来源（OTel vcs 属性，Release Candidate）：仓库地址与线上的提交。
	// vcs.repository.ref.revision 是改名为 vcs.ref.head.revision 之前的旧名
	ResAttrVCSRepositoryURL = resourceAttr("vcs.repository.url.full")
	ResAttrVCSRevision      = resourceAttr("vcs.ref.head.revision", "vcs.repository.ref.revision")
)

// K8sWorkloadAttr 一种工作负载与标它的资源属性
type K8sWorkloadAttr struct {
	Kind string // K8s 的对象种类（Deployment / StatefulSet / DaemonSet）
	Attr ResourceAttr
}

// K8sWorkloadAttrs 按这个顺序认工作负载：第一个非空的
var K8sWorkloadAttrs = []K8sWorkloadAttr{
	{Kind: "Deployment", Attr: ResAttrK8sDeployment},
	{Kind: "StatefulSet", Attr: ResAttrK8sStatefulSet},
	{Kind: "DaemonSet", Attr: ResAttrK8sDaemonSet},
}

// ResourceAttrs 对照表里的全部资源属性（守门测试按它核对查询里出现的名字）
func ResourceAttrs() []ResourceAttr {
	return []ResourceAttr{
		ResAttrEnvironment, ResAttrServiceNamespace, ResAttrServiceVersion, ResAttrServiceInstance,
		ResAttrK8sCluster, ResAttrK8sNamespace, ResAttrK8sPod, ResAttrK8sNode,
		ResAttrK8sDeployment, ResAttrK8sStatefulSet, ResAttrK8sDaemonSet, ResAttrContainerImageTag,
		ResAttrK8sContainer, ResAttrHostName, ResAttrHostID, ResAttrVCSRepositoryURL, ResAttrVCSRevision,
	}
}

// WorkloadRefSep 工作负载种类与名字拼成一个值时的分隔符：K8s 的对象名与种类里都不会出现
const WorkloadRefSep = "/"

// SplitWorkloadRef 拆开「种类/名字」（Agent 的查询把两项拼在一起取，保证取自同一行）；不是这个形状时两项都为空
func SplitWorkloadRef(ref string) (kind, name string) {
	kind, name, ok := strings.Cut(ref, WorkloadRefSep)
	if !ok || kind == "" || name == "" {
		return "", ""
	}
	return kind, name
}
