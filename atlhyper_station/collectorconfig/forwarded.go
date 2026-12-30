package collectorconfig

import (
	"strconv"

	"AtlHyper/atlhyper_agent/podintake/sender"
)

// forwarded.go 数据不是应用自己连过来的两种。
//
// 一种是经本节点的 Agent 转来的：它在每份资源上写着是哪个地址送来的（sender），按那个地址认，结果与直接送来时一个字不差。
//
// 另一种是客户自己的采集器转来的，来的那个连接是采集器的 Pod。数据自己没带 Pod 信息的话，
// attachPodInfo 只能按连接认，会把所有应用都记到那个采集器头上：落在哪、什么版本全不对。认出来的是采集器就把补上的拿掉，宁可空着。
// 先到 Agent 再到这里的也一样：写着的是采集器那个 Pod 的地址。
//
// 按镜像名与 Pod 的标签认（官方的安装包、Operator 装的都带着）；认不出的由 Station 按「同一个工作负载送来好几个服务」再拦一道。
// 应用自己带着的那几项（例如只写了命名空间）照原样留着。

const (
	processorBeforePodInfo = "transform/before_pod_info"
	processorAfterPodInfo  = "transform/after_pod_info"

	// 中间用的几个属性，补完就去掉
	scratch          = sender.Prefix
	scratchUnplaced  = scratch + "unplaced"  // 数据自己没说是哪个 Pod 的
	scratchForwarded = scratch + "forwarded" // 认出来的 Pod 是一个采集器，或不是当时送来的那一个
	scratchImage     = scratch + "image"     // 数据自己带的镜像名
	scratchOwn       = scratch + "own."
	scratchLabel     = scratch + "label."

	attributeImageName = "container.image.name"

	// forwarderImage、forwarderLabel 采集器与日志转发程序的镜像名、标签的值
	forwarderImage = `((otel-collector|opentelemetry-collector|otelcol)[^/]*|(^|/)(alloy|vector|fluent-bit|fluentd))$`
	forwarderLabel = `^((otel|opentelemetry)-collector.*|alloy|vector|fluent-bit|fluentd)$`
)

// placedAttributes 按 Pod 补上的那几项（见 attachPodInfo），除了 Pod 自己的名字、编号：那两项数据里有就不会按连接认
var placedAttributes = []string{"k8s.deployment.name", "k8s.statefulset.name", "k8s.daemonset.name", "k8s.namespace.name", "k8s.node.name", attributeImageTag}

// forwarderLabels 官方安装包与 Operator 把程序的名字写在哪几个标签上
var forwarderLabels = []string{"app.kubernetes.io/name", "app.kubernetes.io/component", "app"}

type podLabel struct {
	TagName string `json:"tag_name"`
	Key     string `json:"key"`
	From    string `json:"from"`
}

// readForwarderLabels 认 Pod 时顺便读这几个标签
func readForwarderLabels() []podLabel {
	labels := make([]podLabel, len(forwarderLabels))
	for i, key := range forwarderLabels {
		labels[i] = podLabel{TagName: scratchLabel + strconv.Itoa(i), Key: key, From: "pod"}
	}
	return labels
}

func attribute(key string) string { return `attributes["` + key + `"]` }

// everySignal 几种信号的资源做同样的事
func everySignal(statements []string) transform {
	group := []statementsGroup{{Context: "resource", Statements: statements}}
	return transform{ErrorMode: ignoreErrors, Traces: group, Metrics: group, Logs: group}
}

// rememberOwnPlace 认 Pod 之前：记下数据自己没说是哪个 Pod 的，与它自己带着的那几项。
// 没说的、又是 Agent 转来的，把 Agent 看到的地址放到 k8s.pod.ip 上：attachPodInfo 按它认，而不是按连接（那是 Agent 自己）
func rememberOwnPlace() transform {
	statements := []string{
		`set(` + attribute(scratchImage) + `, ` + attribute(attributeImageName) + `)`,
		`delete_key(attributes, "` + attributeImageName + `") where ` + attribute(scratchImage) + ` != nil`, // 已经有的不会被盖掉：先拿开，才读得到连过来的 Pod 的
		`set(` + attribute(scratchUnplaced) + `, "yes") where ` + attribute("k8s.pod.uid") + ` == nil and ` + attribute("k8s.pod.name") + ` == nil and ` + attribute("k8s.pod.ip") + ` == nil`,
	}
	for i, key := range placedAttributes {
		statements = append(statements, `set(`+attribute(scratchOwn+strconv.Itoa(i))+`, `+attribute(key)+`) where `+attribute(scratchUnplaced)+` != nil`)
	}
	return everySignal(append(statements, `set(`+attribute("k8s.pod.ip")+`, `+attribute(sender.PodIP)+`) where `+attribute(scratchUnplaced)+` != nil`))
}

// dropForwarderPlace 认完 Pod 之后：来的是一个采集器就把补上的拿掉，放回数据自己带着的。
// Agent 替应用攒着的那一阵里，原来的 Pod 没了、它的地址给了新的一个，认出来的就不是送来的那个：同样拿掉。
// 两个时间写法一样（UTC，Z 结尾），按字比就是比先后；不是这样写的不比
func dropForwarderPlace() transform {
	unplaced := ` where ` + attribute(scratchUnplaced) + ` != nil and `
	statements := []string{`set(` + attribute(scratchForwarded) + `, "yes")` + unplaced + `IsMatch(` + attribute(attributeImageName) + `, "` + forwarderImage + `")`}
	for i := range forwarderLabels {
		statements = append(statements, `set(`+attribute(scratchForwarded)+`, "yes")`+unplaced+`IsMatch(`+attribute(scratchLabel+strconv.Itoa(i))+`, "`+forwarderLabel+`")`)
	}
	started := attribute("k8s.pod.start_time")
	statements = append(statements, `set(`+attribute(scratchForwarded)+`, "yes")`+unplaced+started+` > `+attribute(sender.CreatedBefore)+` and IsMatch(`+started+`, "Z$")`)
	forwarded := ` where ` + attribute(scratchForwarded) + ` != nil`
	for _, key := range append([]string{"k8s.pod.name", "k8s.pod.uid", "k8s.pod.start_time"}, placedAttributes...) {
		statements = append(statements, `delete_key(attributes, "`+key+`")`+forwarded)
	}
	for i, key := range placedAttributes {
		statements = append(statements, `set(`+attribute(key)+`, `+attribute(scratchOwn+strconv.Itoa(i))+`)`+forwarded)
	}
	return everySignal(append(statements,
		`delete_key(attributes, "k8s.pod.ip") where `+attribute(scratchUnplaced)+` != nil`, // 数据自己没有带：是上面放的，直接送来的没有这一项
		`delete_key(attributes, "`+attributeImageName+`")`,                                 // 只为了认才读的，不入库；数据自己带的放回去
		`set(`+attribute(attributeImageName)+`, `+attribute(scratchImage)+`)`,
		`delete_matching_keys(attributes, "^_atl[.]")`,
	))
}
