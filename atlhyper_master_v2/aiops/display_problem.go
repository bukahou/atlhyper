package aiops

// 通知（发往 Slack / 邮件，只有中文）里「什么问题」的写法：信号类型 + 原因码。
// 页面上的同一组叫法在前端的语言文件里（发送记录的标题按代码与参数由前端写）

// signalLabel 证据信号类型的叫法
var signalLabel = map[string]string{
	SignalContainerCrash:      "容器异常",
	SignalWorkloadUnavailable: "工作负载不可用",
	SignalK8sEvent:            "K8s 事件",
	SignalRestarts:            "重启次数异常",
	SignalNotReady:            "容器未就绪",
	SignalResource:            "资源使用异常",
	SignalNodePressure:        "节点压力",
	SignalAPMErrors:           "链路错误率升高",
	SignalAPMLatency:          "链路延迟升高",
	SignalLogErrors:           "错误日志激增",
	SignalAlertCondition:      "告警条件",
	SignalRuntime:             "运行时异常",
	SignalJobFailed:           "Job 失败",
	SignalNodeDown:            "节点不就绪 / 重启",
	SignalOther:               "其他指标异常",
}

// containerReasonLabel 容器 / Pod 的 K8s 原因（容器异常、容器未就绪的原因码）
var containerReasonLabel = map[string]string{
	"CrashLoopBackOff":           "反复被终止",
	"OOMKilled":                  "内存超限被终止",
	"ImagePullBackOff":           "拉不到镜像",
	"ErrImagePull":               "拉不到镜像",
	"InvalidImageName":           "镜像名不对",
	"CreateContainerConfigError": "配置有误",
	"CreateContainerError":       "容器建不起来",
	"RunContainerError":          "容器起不来",
	"ContainerCannotRun":         "容器起不来",
	"StartError":                 "启动出错",
	"Error":                      "出错退出",
	"Evicted":                    "被驱逐",
	ReasonPodTerminating:         "Pod 正在被删除",
}

// jobFailureReasonLabel Job 失败的 K8s 原因
var jobFailureReasonLabel = map[string]string{
	"BackoffLimitExceeded":     "重试次数用完",
	"DeadlineExceeded":         "超过运行期限",
	"PodFailurePolicy":         "按失败策略判为失败",
	"MaxFailedIndexesExceeded": "失败的分片超过上限",
}

// nodeDownReasonLabel 节点不就绪或重启的原因码（aiops/nodedown 的 Reason*）
var nodeDownReasonLabel = map[string]string{"not_ready": "不就绪", "rebooted": "重启过"}

// ProblemLabel 一个问题（信号类型 + 原因码）写成话，如「容器异常（内存超限被终止）」；没登记的原因码原样放进括号
func ProblemLabel(signal, reason string) string {
	label, ok := signalLabel[signal]
	if !ok {
		label = signalLabel[SignalOther]
	}
	if reason == "" {
		return label
	}
	switch signal {
	case SignalWorkloadUnavailable:
		reason += "%"
	case SignalContainerCrash, SignalNotReady:
		if l, ok := containerReasonLabel[reason]; ok {
			reason = l
		}
	case SignalJobFailed:
		if l, ok := jobFailureReasonLabel[reason]; ok {
			reason = l
		}
	case SignalNodeDown:
		if l, ok := nodeDownReasonLabel[reason]; ok {
			reason = l
		}
	}
	return label + "（" + reason + "）"
}
