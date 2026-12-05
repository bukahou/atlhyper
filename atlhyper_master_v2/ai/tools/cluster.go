package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// query_cluster 能做的动作与能查的资源类型：允许名单，只在这里定义一份。
// 发给模型的 schema 枚举来自这里，服务端按同一份 schema 校验 ⇒ 名单外的一律在执行前拦下。
var (
	queryClusterActions = []string{"get", "list", "describe", "get_logs", "get_events", "get_configmap"}
	// 与 Agent 的资源映射一致（atlhyper_agent_v2/service/command），⛔ 不含 Secret
	queryClusterKinds = []string{
		"Pod", "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "CronJob",
		"Service", "Endpoints", "Ingress", "NetworkPolicy", "HorizontalPodAutoscaler",
		"ConfigMap", "PersistentVolumeClaim", "PersistentVolume", "ServiceAccount",
		"ResourceQuota", "LimitRange", "Node", "Namespace", "Event",
	}
	// 系统命名空间：显式指定时拒绝
	queryClusterDeniedNamespaces = []string{"kube-system", "kube-public", "kube-node-lease"}
)

const (
	defaultTailLines = 100
	maxTailLines     = 1000
)

type queryClusterParams struct {
	Action        string `json:"action" jsonschema:"操作：describe 看对象的现状 —— Pod 给整理好的要点（状态、各容器重启次数、上次被终止的原因与退出码、资源申请与上限），看 Pod 状态优先用它；ConfigMap 给有哪些键、谁在用、最近一次改动（不含内容）；其他类型与 get 相同。get 读原始对象（字段多、篇幅长，要原始字段时才用）；list 列出资源；get_events 读最近约 1 小时的 K8s 事件"`
	Kind          string `json:"kind" jsonschema:"资源类型（按 Kubernetes 的写法，如 Pod、Deployment、PersistentVolumeClaim）"`
	Namespace     string `json:"namespace,omitempty" jsonschema:"命名空间。list 可不填以查询全部命名空间；get / describe 需要填写；集群级资源（Node、PersistentVolume、Namespace）不填"`
	Name          string `json:"name,omitempty" jsonschema:"资源名称（list 与 get_events 可不填）"`
	LabelSelector string `json:"label_selector,omitempty" jsonschema:"标签选择器，如 app=nginx（list 时过滤）"`
	Container     string `json:"container,omitempty" jsonschema:"容器名称（get_logs 时多容器 Pod 需要指定）"`
	TailLines     int    `json:"tail_lines,omitempty" jsonschema:"返回日志的尾行数（get_logs 用，不填为 100）"`
	InvolvedKind  string `json:"involved_kind,omitempty" jsonschema:"关联资源类型（get_events 时过滤，如 Pod、Node、Deployment）"`
	InvolvedName  string `json:"involved_name,omitempty" jsonschema:"关联资源名称（get_events 时过滤）"`
}

// 被拦下时的替代办法（给模型的话，渲染进说明末尾与被拦下时的结果；只点名本工具里不会被拦的动作）
const (
	insteadOfContainerLogs = "要看容器为什么退出：describe（kind=Pod）给各容器上次被终止的原因、退出码与重启次数，get_events 给相关的 K8s 事件；" +
		"应用的报错看错误分组与应用经 OpenTelemetry 上报的日志。"
	insteadOfConfigMapData = "要看 ConfigMap 有哪些键、谁在用、最近一次改动：describe（kind=ConfigMap）；内容请用户到资源页查看。"
)

// queryClusterCases query_cluster 每种用法要的权限与数据档（有序，命中第一条）
var queryClusterCases = []toolkit.AccessCase{
	{When: map[string]string{"action": "get_logs"}, Access: toolkit.Access{Permission: toolkit.PermPodLogsRead, Sensitivity: toolkit.S2Credential}, Label: toolkit.LabelContainerLogs, Instead: insteadOfContainerLogs},
	{When: map[string]string{"action": "get_configmap"}, Access: toolkit.Access{Permission: toolkit.PermSecretRead, Sensitivity: toolkit.S2Credential}, Label: toolkit.LabelConfigMapData, Instead: insteadOfConfigMapData},
	// ConfigMap 的原始对象就是它的内容
	{When: map[string]string{"action": "get", "kind": "ConfigMap"}, Access: toolkit.Access{Permission: toolkit.PermSecretRead, Sensitivity: toolkit.S2Credential}, Label: toolkit.LabelConfigMapData, Instead: insteadOfConfigMapData},
	// ConfigMap 的现状：与页面 ConfigMap 详情对 0 级给的同一份（键、谁在用、最近一次改动），不含内容
	{When: map[string]string{"action": "describe", "kind": "ConfigMap"}, Access: toolkit.Access{Permission: toolkit.PermClusterRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"action": "list", "kind": "ConfigMap"}, Access: toolkit.Access{Permission: toolkit.PermSecretRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"action": "get_events"}, Access: toolkit.Access{Permission: toolkit.PermEventsRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"action": "list"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S0Shape}},
	// 原始对象（含 env 字面值）
	{When: map[string]string{"action": "get"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelWorkloadObject},
	{When: map[string]string{"action": "describe"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelWorkloadObject},
}

// queryClusterViewAt 被拦下时人在资源页上去哪儿看：读容器日志 → 那个 Pod；读 ConfigMap 内容 → 那个 ConfigMap
func queryClusterViewAt(p queryClusterParams, c toolkit.AccessCase) *toolkit.ViewTarget {
	if p.Namespace == "" || p.Name == "" {
		return nil
	}
	switch c.Label {
	case toolkit.LabelContainerLogs:
		return &toolkit.ViewTarget{Kind: "pod", Namespace: p.Namespace, Name: p.Name}
	case toolkit.LabelConfigMapData:
		return &toolkit.ViewTarget{Kind: "configmap", Namespace: p.Namespace, Name: p.Name}
	}
	return nil
}

func queryClusterTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[queryClusterParams]{
		Name: "query_cluster",
		Refs: func(p queryClusterParams) []toolkit.Ref {
			if p.Action == "get_events" {
				kind := p.InvolvedKind
				if kind == "" {
					kind = "Pod"
				}
				return kindRef(kind, p.Namespace, p.InvolvedName)
			}
			return kindRef(p.Kind, p.Namespace, p.Name)
		},
		Description: "经集群里的 AtlHyper Agent 读取 Kubernetes 的实时数据（只读）：资源对象与最近的事件。" +
			"排查具体资源的当前状态时用；同一回复里可以并行调用多次。" +
			"看 Pod 的状态、重启次数、上次被终止的原因与退出码、资源上下限，用 describe（给整理好的要点）；要原始对象时才用 get。",
		Permission: toolkit.PermWorkloadEnvRead,
		Cases:      queryClusterCases,
		ViewAt:     queryClusterViewAt,
		// 只有读容器日志用的参数：读容器日志被拦下的通道上，清单里一起去掉
		UsedOnlyWith: map[string]toolkit.ParamValue{
			"container":  {Param: "action", Value: "get_logs"},
			"tail_lines": {Param: "action", Value: "get_logs"},
		},
		Refine: func(s *jsonschema.Schema) {
			s.Properties["action"].Enum = anySlice(queryClusterActions)
			s.Properties["kind"].Enum = anySlice(queryClusterKinds)
			s.Properties["tail_lines"].Minimum = ptr(1.0)
			s.Properties["tail_lines"].Maximum = ptr(float64(maxTailLines))
		},
		Handler: func(ctx context.Context, clusterID string, p queryClusterParams) (string, error) {
			if slices.Contains(queryClusterDeniedNamespaces, p.Namespace) {
				return "", fmt.Errorf("命名空间 %s 是系统命名空间，AI 不允许访问", p.Namespace)
			}
			if p.Action == "describe" && p.Kind == "ConfigMap" {
				return describeConfigMap(ctx, d, clusterID, p)
			}
			action, params, err := queryClusterCommand(p)
			if err != nil {
				return "", err
			}
			out, err := runCommand(ctx, d, &model.CreateCommandRequest{
				ClusterID:       clusterID,
				Action:          action,
				TargetKind:      p.Kind,
				TargetNamespace: p.Namespace,
				TargetName:      p.Name,
				Source:          command.SourceAI,
				Params:          params,
			})
			if err != nil || p.Kind != "Pod" {
				return out, err
			}
			if p.Action == "describe" {
				return describePod(out) // 要点里只有终止的原因与退出码
			}
			if p.Action == "get" {
				return withoutTerminationMessages(out)
			}
			return out, nil
		},
	})
}

// podStatusLists Pod 状态里带容器终止信息的几个列表
var podStatusLists = []string{"containerStatuses", "initContainerStatuses", "ephemeralContainerStatuses"}

// withoutTerminationMessages Pod 原始对象去掉容器终止信息里的文字（state / lastState 的 terminated.message）：
// 容器可以把日志尾部写成终止信息（terminationMessagePolicy: FallbackToLogsOnError），属于凭据档，不交给 AI。
// 原因、退出码、时间照留。解析不了时报错（⛔ 不原样交出）
func withoutTerminationMessages(raw string) (string, error) {
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return "", fmt.Errorf("解析 Pod 对象失败: %w", err)
	}
	status, _ := obj["status"].(map[string]any)
	for _, list := range podStatusLists {
		items, _ := status[list].([]any)
		for _, item := range items {
			cs, _ := item.(map[string]any)
			for _, key := range []string{"state", "lastState"} {
				st, _ := cs[key].(map[string]any)
				if term, ok := st["terminated"].(map[string]any); ok {
					delete(term, "message")
				}
			}
		}
	}
	return marshal(obj)
}

// describeConfigMap ConfigMap 的现状：调页面 ConfigMap 详情的同一个查询（键、谁在用、最近一次改动；不含内容，不经 Agent）
func describeConfigMap(ctx context.Context, d Deps, clusterID string, p queryClusterParams) (string, error) {
	if p.Namespace == "" || p.Name == "" {
		return "", fmt.Errorf("%w：describe ConfigMap 需要填写 namespace 与 name", toolkit.ErrInvalidParams)
	}
	if d.ConfigMaps == nil {
		return "", errors.New("ConfigMap 详情没有接上")
	}
	detail, err := d.ConfigMaps.GetConfigMapDetail(ctx, clusterID, p.Namespace, p.Name)
	if err != nil {
		return "", fmt.Errorf("读 ConfigMap 详情失败: %w", err)
	}
	if detail == nil {
		return "", fmt.Errorf("%w：ConfigMap %s/%s", toolkit.ErrNotFound, p.Namespace, p.Name)
	}
	return marshal(detail)
}

// queryClusterCommand 工具参数 → 下发给 Agent 的指令：get_logs / get_configmap 有专用动作，其余走 dynamic
func queryClusterCommand(p queryClusterParams) (string, map[string]any, error) {
	switch p.Action {
	case "get", "describe", "get_logs", "get_configmap":
		if p.Name == "" {
			return "", nil, fmt.Errorf("%s 需要填写 name", p.Action)
		}
	}
	switch p.Action {
	case "get_logs":
		tail := p.TailLines
		if tail == 0 {
			tail = defaultTailLines
		}
		return command.ActionGetLogs, command.GetLogsParams{Container: p.Container, TailLines: int64(tail)}.ToParams(), nil
	case "get_configmap":
		return command.ActionGetConfigMap, map[string]any{}, nil
	default:
		params := map[string]any{"command": p.Action, "kind": p.Kind}
		if p.LabelSelector != "" {
			params["label_selector"] = p.LabelSelector
		}
		if p.InvolvedKind != "" {
			params["involved_kind"] = p.InvolvedKind
		}
		if p.InvolvedName != "" {
			params["involved_name"] = p.InvolvedName
		}
		return command.ActionDynamic, params, nil
	}
}

// ErrNoIssuer ctx 里没有「这次调用替谁做」：不下发（⛔ 不按无主的指令下发）
var ErrNoIssuer = errors.New("没有下发者，拒绝下发指令")

// runCommand 下发指令并等结果；下发者取自 ctx 里的 toolkit.Invocation（由 ai/toolbase 放进去），指令编号记回它。
// Agent 报告失败时返回错误（⛔ 不当作正常结果）
func runCommand(ctx context.Context, d Deps, req *model.CreateCommandRequest) (string, error) {
	inv, ok := toolkit.InvocationFrom(ctx)
	if !ok {
		return "", ErrNoIssuer
	}
	req.UserID, req.Issuer, req.HistorySource = inv.UserID, inv.Issuer, inv.HistorySource
	req.CommandID = uuid.NewString()
	inv.RecordCommand(req.CommandID)
	result, err := d.Commands.ExecuteCommandSync(ctx, req, d.ToolTimeout)
	if err != nil {
		return "", fmt.Errorf("执行指令失败: %w", err)
	}
	if !result.Success {
		return "", fmt.Errorf("执行失败: %s", result.Error)
	}
	return result.Output, nil
}

func anySlice(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func ptr[T any](v T) *T { return &v }
