package collectorconfig

import "strconv"

// forwarded.go 应用的数据先发给客户自己的采集器、再转到这里时，来的那个连接是采集器的 Pod。数据自己没带 Pod 信息的话，
// attachPodInfo 只能按连接认，会把所有应用都记到那个采集器头上：落在哪、什么版本全不对。认出来的是采集器就把补上的拿掉，宁可空着。
//
// 按镜像名与 Pod 的标签认（官方的安装包、Operator 装的都带着）；认不出的由 Station 按「同一个工作负载送来好几个服务」再拦一道。
// 应用自己带着的那几项（例如只写了命名空间）照原样留着。

const (
	processorBeforePodInfo = "transform/before_pod_info"
	processorAfterPodInfo  = "transform/after_pod_info"

	// 中间用的几个属性，补完就去掉
	scratch          = "_atl."
	scratchUnplaced  = scratch + "unplaced"  // 数据自己没说是哪个 Pod 的
	scratchForwarded = scratch + "forwarded" // 认出来的 Pod 是一个采集器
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

// rememberOwnPlace 认 Pod 之前：记下数据自己没说是哪个 Pod 的，与它自己带着的那几项
func rememberOwnPlace() transform {
	statements := []string{
		`set(` + attribute(scratchImage) + `, ` + attribute(attributeImageName) + `)`,
		`delete_key(attributes, "` + attributeImageName + `") where ` + attribute(scratchImage) + ` != nil`, // 已经有的不会被盖掉：先拿开，才读得到连过来的 Pod 的
		`set(` + attribute(scratchUnplaced) + `, "yes") where ` + attribute("k8s.pod.uid") + ` == nil and ` + attribute("k8s.pod.name") + ` == nil and ` + attribute("k8s.pod.ip") + ` == nil`,
	}
	for i, key := range placedAttributes {
		statements = append(statements, `set(`+attribute(scratchOwn+strconv.Itoa(i))+`, `+attribute(key)+`) where `+attribute(scratchUnplaced)+` != nil`)
	}
	return everySignal(statements)
}

// dropForwarderPlace 认完 Pod 之后：来的是一个采集器就把补上的拿掉，放回数据自己带着的
func dropForwarderPlace() transform {
	unplaced := ` where ` + attribute(scratchUnplaced) + ` != nil and `
	statements := []string{`set(` + attribute(scratchForwarded) + `, "yes")` + unplaced + `IsMatch(` + attribute(attributeImageName) + `, "` + forwarderImage + `")`}
	for i := range forwarderLabels {
		statements = append(statements, `set(`+attribute(scratchForwarded)+`, "yes")`+unplaced+`IsMatch(`+attribute(scratchLabel+strconv.Itoa(i))+`, "`+forwarderLabel+`")`)
	}
	forwarded := ` where ` + attribute(scratchForwarded) + ` != nil`
	for _, key := range append([]string{"k8s.pod.name", "k8s.pod.uid", "k8s.pod.start_time"}, placedAttributes...) {
		statements = append(statements, `delete_key(attributes, "`+key+`")`+forwarded)
	}
	for i, key := range placedAttributes {
		statements = append(statements, `set(`+attribute(key)+`, `+attribute(scratchOwn+strconv.Itoa(i))+`)`+forwarded)
	}
	return everySignal(append(statements,
		`delete_key(attributes, "`+attributeImageName+`")`, // 只为了认才读的，不入库；数据自己带的放回去
		`set(`+attribute(attributeImageName)+`, `+attribute(scratchImage)+`)`,
		`delete_matching_keys(attributes, "^_atl[.]")`,
	))
}
