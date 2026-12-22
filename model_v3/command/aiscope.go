package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/testtools"
)

// 来源 AI 的查询能读什么：允许名单只在这一份，Master 与 Agent 共用（Agent 先收窄一次，Master 对结果再收窄一次，同一函数、幂等）。
// 页面自己的查询（来源 web）不收窄。
//
// 日志属性与资源类型是允许名单：名单外的不是特意禁，是没放行（请求头、SQL 语句、完整网址、用户信息、堆栈都不在名单里）。
// 系统命名空间是唯一的禁止名单：命名空间是动态的、无法逐个放行。

// AIReadableKinds 来源 AI 的动态查询能读的资源类型（⛔ 不含 Secret）。Master 发给模型的 kind 枚举、Agent 的类型 → API 路径表都以它为准（测试核对）
var AIReadableKinds = []string{
	"Pod", "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "CronJob",
	"Service", "Endpoints", "Ingress", "NetworkPolicy", "HorizontalPodAutoscaler",
	"ConfigMap", "PersistentVolumeClaim", "PersistentVolume", "ServiceAccount",
	"ResourceQuota", "LimitRange", "Node", "Namespace", "Event",
}

// AISystemNamespaces 来源 AI 看不到的命名空间：显式指定时拒绝，不指定时从列表结果里去掉这些命名空间的行
var AISystemNamespaces = []string{"kube-system", "kube-public", "kube-node-lease"}

// AILogAttributeKeys 来源 AI 的日志查询能带出的属性键（属性与资源两处共用）：OpenTelemetry 语义约定里的结构字段。
// 旧版语义约定的名字与新名并列（埋点的 SDK 版本不一）
var AILogAttributeKeys = []string{
	// 服务与部署
	"service.name", "service.namespace", "service.version", "deployment.environment.name", "deployment.environment",
	// Kubernetes
	"k8s.namespace.name", "k8s.pod.name", "k8s.container.name", "k8s.node.name",
	"k8s.deployment.name", "k8s.statefulset.name", "k8s.daemonset.name", "k8s.replicaset.name", "k8s.job.name", "k8s.cronjob.name",
	// 代码位置
	"code.function.name", "code.file.path", "code.line.number", "code.function", "code.filepath", "code.lineno",
	// 异常（类型与信息；堆栈不在名单里）
	"exception.type", "exception.message", "error.type",
	// HTTP（方法、路由模板、状态码；完整网址、查询串、请求头不在名单里）
	"http.request.method", "http.response.status_code", "http.route", "http.method", "http.status_code",
	// RPC
	"rpc.system", "rpc.service", "rpc.method", "rpc.grpc.status_code",
	// 数据库与消息（系统与操作名；语句不在名单里）
	"db.system.name", "db.operation.name", "db.system", "db.operation",
	"messaging.system", "messaging.operation.name", "messaging.operation",
}

// AILogTextRunes 交给 AI 的日志里自由文本（正文、exception.message）截到多少个字符
const AILogTextRunes = 200

// aiLogTextKeys 名单内、但是自由文本的属性：与正文同截
var aiLogTextKeys = []string{"exception.message"}

// lastAppliedAnnotation kubectl apply 留下的上一次配置（与 spec 重复；对 ConfigMap 就是内容）
const lastAppliedAnnotation = "kubectl.kubernetes.io/last-applied-configuration"

// podStatusLists Pod 状态里带容器终止信息的几个列表
var podStatusLists = []string{"containerStatuses", "initContainerStatuses", "ephemeralContainerStatuses"}

// ErrNotAIObject 来源 AI 的结果不是预期的 K8s 对象 / 列表 / 日志结果：收窄不了就不交出（失败即关）
var ErrNotAIObject = errors.New("结果不是可以按名单收窄的形状")

// Narrowing 来源 AI 的结果按名单去掉了什么（只计数）
type Narrowing struct {
	Attributes int `json:"attributes"` // 日志里名单外的属性
	Fields     int `json:"fields"`     // 对象里不交给 AI 的字段（last-applied 注解、容器终止信息的文字、测试工具名单里的注解）
	Rows       int `json:"rows"`       // 不带命名空间的列表里系统命名空间的行
}

// Add 两次收窄合计
func (n Narrowing) Add(o Narrowing) Narrowing {
	return Narrowing{Attributes: n.Attributes + o.Attributes, Fields: n.Fields + o.Fields, Rows: n.Rows + o.Rows}
}

// IsZero 什么也没去掉
func (n Narrowing) IsZero() bool { return n == Narrowing{} }

// OrNil 什么也没去掉时为 nil（接口里不给这个字段）
func (n Narrowing) OrNil() *Narrowing {
	if n.IsZero() {
		return nil
	}
	return &n
}

// IsAISystemNamespace 是不是来源 AI 看不到的系统命名空间
func IsAISystemNamespace(ns string) bool { return slices.Contains(AISystemNamespaces, ns) }

// AILogEntry 交给 AI 的一条日志：按名单收窄过，带去掉了几个属性（页面的查询不收窄，用的是 logmodel.Entry）
type AILogEntry struct {
	logmodel.Entry
	DroppedAttributes int `json:"droppedAttributes,omitempty"`
}

// AILogResult 交给 AI 的一次日志搜索结果（与 logmodel.QueryResult 同形，每条多一个去掉的个数）
type AILogResult struct {
	Logs   []AILogEntry    `json:"logs"`
	Total  int64           `json:"total"`
	Facets logmodel.Facets `json:"facets"`
}

// NarrowLogEntryForAI 按名单收窄一条日志：属性与资源里名单外的键去掉，exception.message 截到 AILogTextRunes；
// 返回这一次去掉了几个（已收窄过的再过一遍为 0）
func NarrowLogEntryForAI(e *logmodel.Entry) int {
	return narrowAttributes(e.Attributes) + narrowAttributes(e.Resource)
}

// NarrowLogsForAI 一次日志搜索的结果逐条收窄（执行方用）；返回交给 AI 的结果与一共去掉的属性个数
func NarrowLogsForAI(res *logmodel.QueryResult) (*AILogResult, int) {
	out := &AILogResult{Logs: make([]AILogEntry, len(res.Logs)), Total: res.Total, Facets: res.Facets}
	total := 0
	for i := range res.Logs {
		e := AILogEntry{Entry: res.Logs[i]}
		e.DroppedAttributes = NarrowLogEntryForAI(&e.Entry)
		total += e.DroppedAttributes
		out.Logs[i] = e
	}
	return out, total
}

func narrowAttributes(attrs map[string]string) int {
	dropped := 0
	for k, v := range attrs {
		if !slices.Contains(AILogAttributeKeys, k) {
			delete(attrs, k)
			dropped++
			continue
		}
		if slices.Contains(aiLogTextKeys, k) {
			attrs[k] = clipRunes(v, AILogTextRunes)
		}
	}
	return dropped
}

// clipRunes 超过 n 个字符时截断并加省略号（已截过的不再变）
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n+1 {
		return s
	}
	return string(r[:n]) + "…"
}

// NarrowLogResultForAI 交给 AI 的日志结果（AILogResult 的 JSON；旧版 Agent 给的是 logmodel.QueryResult，同形）逐条再收窄；
// 每条的 droppedAttributes 累加，返回收窄后的 JSON 与这一次去掉的属性个数。不是日志结果的 JSON 报错
func NarrowLogResultForAI(raw []byte) ([]byte, int, error) {
	var res AILogResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, 0, fmt.Errorf("%w：日志结果解析失败: %v", ErrNotAIObject, err)
	}
	dropped := 0
	for i := range res.Logs {
		n := NarrowLogEntryForAI(&res.Logs[i].Entry)
		res.Logs[i].DroppedAttributes += n
		dropped += n
	}
	if dropped == 0 {
		return raw, 0, nil
	}
	out, err := json.Marshal(res)
	if err != nil {
		return nil, 0, err
	}
	return out, dropped, nil
}

// NarrowObjectForAI 按字段规则收窄一个 K8s 原始对象（按 JSON 路径处理，⛔ 不按文本匹配）：
// 去掉 managedFields、last-applied 注解、各容器 state / lastState 的终止信息文字（原因、退出码、时间照留）。
// 返回收窄后的 JSON 与去掉了几个字段（managedFields 只是篇幅，不计）；没去掉什么时原样返回。
// 不是 K8s 对象（不是带 kind 的 JSON 对象）报错
func NarrowObjectForAI(raw []byte) ([]byte, int, error) {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, 0, fmt.Errorf("%w：对象解析失败: %v", ErrNotAIObject, err)
	}
	if kind, _ := obj["kind"].(string); kind == "" {
		return nil, 0, fmt.Errorf("%w：不是 Kubernetes 对象（没有 kind）", ErrNotAIObject)
	}
	changed := false
	fields := 0
	if meta, ok := obj["metadata"].(map[string]any); ok {
		if _, ok := meta["managedFields"]; ok {
			delete(meta, "managedFields")
			changed = true
		}
		if ann, ok := meta["annotations"].(map[string]any); ok {
			if _, ok := ann[lastAppliedAnnotation]; ok {
				delete(ann, lastAppliedAnnotation)
				fields++
			}
		}
	}
	status, _ := obj["status"].(map[string]any)
	for _, list := range podStatusLists {
		items, _ := status[list].([]any)
		for _, item := range items {
			cs, _ := item.(map[string]any)
			for _, key := range []string{"state", "lastState"} {
				st, _ := cs[key].(map[string]any)
				if term, ok := st["terminated"].(map[string]any); ok {
					if _, ok := term["message"]; ok {
						delete(term, "message")
						fields++
					}
				}
			}
		}
	}
	if fields == 0 && !changed {
		return raw, 0, nil
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return nil, 0, err
	}
	return out, fields, nil
}

// FilterSystemNamespaceItems 一个 K8s 列表（带 items 的 JSON）去掉系统命名空间的行（= FilterAIItems 不带测试工具名单）
func FilterSystemNamespaceItems(raw []byte) ([]byte, int, error) {
	return FilterAIItems(raw, testtools.List{})
}

// FilterAIItems 一个 K8s 列表（带 items 的 JSON）去掉不交给 AI 的行；返回去掉后的 JSON 与去掉了几行：
// 系统命名空间与名单命名空间里的对象；命名空间列表里名单上的那几个；关联对象在名单命名空间里、或来源（apiVersion）命中名单前缀的事件。
// 集群级对象（没有命名空间）照留；没去掉什么时原样返回。不是列表报错
func FilterAIItems(raw []byte, hidden testtools.List) ([]byte, int, error) {
	var list map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, 0, fmt.Errorf("%w：列表解析失败: %v", ErrNotAIObject, err)
	}
	items, ok := list["items"].([]any)
	if !ok {
		if _, has := list["items"]; has && list["items"] == nil {
			return raw, 0, nil // 空列表（items: null）
		}
		return nil, 0, fmt.Errorf("%w：不是列表（没有 items）", ErrNotAIObject)
	}
	namespaceList := list["kind"] == "NamespaceList"
	kept := make([]any, 0, len(items))
	for _, item := range items {
		m, _ := item.(map[string]any)
		if hiddenItem(m, namespaceList, hidden) {
			continue
		}
		kept = append(kept, item)
	}
	rows := len(items) - len(kept)
	if rows == 0 {
		return raw, 0, nil
	}
	list["items"] = kept
	out, err := json.Marshal(list)
	if err != nil {
		return nil, 0, err
	}
	return out, rows, nil
}

// hiddenItem 列表里的一行要不要去掉（按字段判）
func hiddenItem(m map[string]any, namespaceList bool, hidden testtools.List) bool {
	meta, _ := m["metadata"].(map[string]any)
	ns, _ := meta["namespace"].(string)
	if IsAISystemNamespace(ns) || hidden.HasNamespace(ns) {
		return true
	}
	if name, _ := meta["name"].(string); namespaceList && hidden.HasNamespace(name) {
		return true
	}
	// 事件：core/v1 的 involvedObject 与 events.k8s.io/v1 的 regarding
	for _, key := range []string{"involvedObject", "regarding"} {
		ref, _ := m[key].(map[string]any)
		refNS, _ := ref["namespace"].(string)
		apiVersion, _ := ref["apiVersion"].(string)
		if hidden.HasNamespace(refNS) || hidden.HasEventSource(apiVersion) {
			return true
		}
	}
	return false
}

// DropHiddenAnnotations 一个 K8s 对象或列表（JSON）里每个 annotations 去掉键命中测试工具名单前缀的项（testtools.List.DropAnnotations）；
// 返回去掉后的 JSON 与去掉了几个。名单里没有注解前缀或没去掉什么时原样返回；不是 JSON 报错（失败即关）
func DropHiddenAnnotations(raw []byte, hidden testtools.List) ([]byte, int, error) {
	if len(hidden.AnnotationPrefixes) == 0 {
		return raw, 0, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, 0, fmt.Errorf("%w：结果解析失败: %v", ErrNotAIObject, err)
	}
	n := hidden.DropAnnotations(v)
	if n == 0 {
		return raw, 0, nil
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, 0, err
	}
	return out, n, nil
}

// CheckAINamespace 来源 AI 的指令显式指定了系统命名空间：拒绝（执行方自己守门）
func CheckAINamespace(source, namespace string) error {
	if source == SourceAI && IsAISystemNamespace(namespace) {
		return fmt.Errorf("%w：命名空间 %q 是系统命名空间，来源 %q 不能访问", ErrActionNotPermitted, namespace, source)
	}
	return nil
}
