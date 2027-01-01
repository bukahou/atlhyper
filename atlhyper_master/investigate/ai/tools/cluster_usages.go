package tools

import "AtlHyper/atlhyper_master/investigate/ai/toolkit"

// query_cluster 能做的动作：允许名单，只在这里定义一份。能查的资源类型与系统命名空间是 Master 与 Agent 共用的那一份
// （model_v3/command/aiscope.go）。发给模型的 schema 枚举来自这里，服务端按同一份 schema 校验 ⇒ 名单外的一律在执行前拦下。
var queryClusterActions = []string{"get", "list", "describe", "get_logs", "get_events", "get_configmap", actionUsage}

// 给 AI 的容器日志行数：不填为 defaultTailLines，最多 maxTailLines（网页看 Pod 日志另有自己的上限）
const (
	defaultTailLines = 100
	maxTailLines     = 200
)

type queryClusterParams struct {
	Action        string `json:"action" jsonschema:"操作：describe 看对象的现状 —— Pod 给整理好的要点（状态、各容器重启次数、上次被终止的原因与退出码、资源申请与上限），看 Pod 状态优先用它；Deployment / StatefulSet / DaemonSet 在原始对象之外另给下面各 Pod 的现状（见工具说明）；ConfigMap 给有哪些键、每个键多大（字节数）、谁在用、最近一次改动（不含内容）；其他类型与 get 相同。get 读原始对象（字段多、篇幅长，要原始字段时才用）；list 列出资源；get_events 读最近约 1 小时的 K8s 事件；get_logs 读 Pod 里一个容器最后的若干行日志（previous=true 读上一次运行，即被结束前那个容器的；容器被结束过、又重启了才有）；usage 看一段时间的 CPU、内存用量"`
	Kind          string `json:"kind" jsonschema:"资源类型（按 Kubernetes 的写法，如 Pod、Deployment、PersistentVolumeClaim）"`
	Namespace     string `json:"namespace,omitempty" jsonschema:"命名空间。list 可不填以查询全部命名空间；get / describe 需要填写；集群级资源（Node、PersistentVolume、Namespace）不填"`
	Name          string `json:"name,omitempty" jsonschema:"资源名称（list 与 get_events 可不填）"`
	LabelSelector string `json:"label_selector,omitempty" jsonschema:"标签选择器，如 app=nginx（list 时过滤）"`
	Container     string `json:"container,omitempty" jsonschema:"容器名称（get_logs 时多容器 Pod 需要指定）"`
	TailLines     int    `json:"tail_lines,omitempty" jsonschema:"返回日志的尾行数（get_logs 用，不填为 100，最多 200）"`
	Previous      bool   `json:"previous,omitempty" jsonschema:"读上一次运行（被结束前那个容器）的日志（get_logs 用；不填读当前运行的）"`
	InvolvedKind  string `json:"involved_kind,omitempty" jsonschema:"关联资源类型（get_events 时过滤，如 Pod、Node、Deployment）"`
	InvolvedName  string `json:"involved_name,omitempty" jsonschema:"关联资源名称（get_events 时过滤）"`
	Since         string `json:"since,omitempty" jsonschema:"usage 用：最近多久，如 30m、6h（不填为 1h）；与 start / end 只给一种"`
	Start         string `json:"start,omitempty" jsonschema:"usage 用：某一段时间的开始（RFC 3339，带时区偏移），与 end 成对给"`
	End           string `json:"end,omitempty" jsonschema:"usage 用：那一段的结束（RFC 3339，带偏移）"`
}

// 被拦下时的替代办法（给模型的话，渲染进说明末尾与被拦下时的结果；只点名本工具里不会被拦的动作）
const insteadOfConfigMapData = "要看 ConfigMap 有哪些键、每个键多大、谁在用、最近一次改动：describe（kind=ConfigMap）；内容请用户到资源页查看。"

// queryClusterCases query_cluster 每种用法要的权限与数据档（有序，命中第一条）
var queryClusterCases = []toolkit.AccessCase{
	// 容器日志与日志正文同档（内容）；权限与网页看 Pod 日志相同；正文不落库（toolbase 的留存规则按稳定键认）
	{When: map[string]string{"action": "get_logs"}, Access: toolkit.Access{Permission: toolkit.PermPodLogsRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelContainerLogs},
	{When: map[string]string{"action": "get_configmap"}, Access: toolkit.Access{Permission: toolkit.PermSecretRead, Sensitivity: toolkit.S2Credential}, Label: toolkit.LabelConfigMapData, Instead: insteadOfConfigMapData},
	// ConfigMap 的原始对象就是它的内容
	{When: map[string]string{"action": "get", "kind": "ConfigMap"}, Access: toolkit.Access{Permission: toolkit.PermSecretRead, Sensitivity: toolkit.S2Credential}, Label: toolkit.LabelConfigMapData, Instead: insteadOfConfigMapData},
	// ConfigMap 的现状：与页面 ConfigMap 详情对 0 级给的同一份（键、每个键多大、谁在用、最近一次改动），不含内容
	{When: map[string]string{"action": "describe", "kind": "ConfigMap"}, Access: toolkit.Access{Permission: toolkit.PermClusterRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"action": "list", "kind": "ConfigMap"}, Access: toolkit.Access{Permission: toolkit.PermSecretRead, Sensitivity: toolkit.S0Shape}},
	// 用量曲线：与服务详情、Pod 卡片的曲线同一项权限
	{When: map[string]string{"action": actionUsage}, Access: toolkit.Access{Permission: toolkit.PermMetricsRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"action": "get_events"}, Access: toolkit.Access{Permission: toolkit.PermEventsRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"action": "list"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S0Shape}},
	// 原始对象（含 env 字面值）
	{When: map[string]string{"action": "get"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelWorkloadObject},
	{When: map[string]string{"action": "describe"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelWorkloadObject},
}
