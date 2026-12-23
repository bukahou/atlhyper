package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

// query_cluster 能做的动作：允许名单，只在这里定义一份。能查的资源类型与系统命名空间是 Master 与 Agent 共用的那一份
// （model_v3/command/aiscope.go）。发给模型的 schema 枚举来自这里，服务端按同一份 schema 校验 ⇒ 名单外的一律在执行前拦下。
var queryClusterActions = []string{"get", "list", "describe", "get_logs", "get_events", "get_configmap"}

// 给 AI 的容器日志行数：不填为 defaultTailLines，最多 maxTailLines（网页看 Pod 日志另有自己的上限）
const (
	defaultTailLines = 100
	maxTailLines     = 200
)

type queryClusterParams struct {
	Action        string `json:"action" jsonschema:"操作：describe 看对象的现状 —— Pod 给整理好的要点（状态、各容器重启次数、上次被终止的原因与退出码、资源申请与上限），看 Pod 状态优先用它；Deployment / StatefulSet / DaemonSet 在原始对象之外另给下面各 Pod 的现状（见工具说明）；ConfigMap 给有哪些键、每个键多大（字节数）、谁在用、最近一次改动（不含内容）；其他类型与 get 相同。get 读原始对象（字段多、篇幅长，要原始字段时才用）；list 列出资源；get_events 读最近约 1 小时的 K8s 事件；get_logs 读 Pod 里一个容器最后的若干行日志（previous=true 读上一次运行，即被结束前那个容器的；容器被结束过、又重启了才有）"`
	Kind          string `json:"kind" jsonschema:"资源类型（按 Kubernetes 的写法，如 Pod、Deployment、PersistentVolumeClaim）"`
	Namespace     string `json:"namespace,omitempty" jsonschema:"命名空间。list 可不填以查询全部命名空间；get / describe 需要填写；集群级资源（Node、PersistentVolume、Namespace）不填"`
	Name          string `json:"name,omitempty" jsonschema:"资源名称（list 与 get_events 可不填）"`
	LabelSelector string `json:"label_selector,omitempty" jsonschema:"标签选择器，如 app=nginx（list 时过滤）"`
	Container     string `json:"container,omitempty" jsonschema:"容器名称（get_logs 时多容器 Pod 需要指定）"`
	TailLines     int    `json:"tail_lines,omitempty" jsonschema:"返回日志的尾行数（get_logs 用，不填为 100，最多 200）"`
	Previous      bool   `json:"previous,omitempty" jsonschema:"读上一次运行（被结束前那个容器）的日志（get_logs 用；不填读当前运行的）"`
	InvolvedKind  string `json:"involved_kind,omitempty" jsonschema:"关联资源类型（get_events 时过滤，如 Pod、Node、Deployment）"`
	InvolvedName  string `json:"involved_name,omitempty" jsonschema:"关联资源名称（get_events 时过滤）"`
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
	{When: map[string]string{"action": "get_events"}, Access: toolkit.Access{Permission: toolkit.PermEventsRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"action": "list"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S0Shape}},
	// 原始对象（含 env 字面值）
	{When: map[string]string{"action": "get"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelWorkloadObject},
	{When: map[string]string{"action": "describe"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelWorkloadObject},
}

// queryClusterViewAt 被拦下时人在资源页上去哪儿看：读 ConfigMap 内容 → 那个 ConfigMap
func queryClusterViewAt(p queryClusterParams, c toolkit.AccessCase) *toolkit.ViewTarget {
	if p.Namespace == "" || p.Name == "" || c.Label != toolkit.LabelConfigMapData {
		return nil
	}
	return &toolkit.ViewTarget{Kind: "configmap", Namespace: p.Namespace, Name: p.Name}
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
			"看 Pod 的状态、重启次数、上次被终止的原因与退出码、资源上下限，用 describe（给整理好的要点）；要原始对象时才用 get。" +
			"一个工作负载为什么老重启、起不来，对 Deployment / StatefulSet / DaemonSet 用一次 describe 就够，不用逐个 Pod 查：" +
			fmt.Sprintf("pods 是下面各 Pod 的状态、近 24 小时重启（restarts24h，count 为 null 是说不清几次，看 note 与 atLeast）、上次终止的原因 / 退出码 / 时刻与探针配置（超过 %d 个时先列有问题的，其余只给个数）；", maxDescribedPods) +
			"warningEvents 是工作负载、ReplicaSet 与各 Pod 近 24 小时合并后的 Warning 事件；logTails 是近 24 小时终止过的容器终止前后的日志末尾。" +
			"空列表是没有；podsStatus、warningEvents.status 为 unavailable 或 stale 是没读到，…Hidden 为真是没有权限，都不等于没有。" +
			"按对象实际的类型查：Pod 归谁管看上下文 Pod 一节的「所属」或 describe 这个 Pod，⛔ 不要拿 Pod 名当 Deployment 名；" +
			"所属是自定义资源（operator 管的对象）时它不在可查的类型里，查 Pod 本身与同命名空间的其他对象。" +
			"系统命名空间（" + strings.Join(command.AISystemNamespaces, "、") + "）不在可查范围：不带命名空间的列表与事件里也没有它们的行。",
		Permission: toolkit.PermWorkloadEnvRead,
		Cases:      queryClusterCases,
		ViewAt:     queryClusterViewAt,
		// 只有读容器日志用的参数：读容器日志被拦下的通道上（没登记的通道按形状档），清单里一起去掉
		UsedOnlyWith: map[string]toolkit.ParamValue{
			"container":  {Param: "action", Value: "get_logs"},
			"tail_lines": {Param: "action", Value: "get_logs"},
			"previous":   {Param: "action", Value: "get_logs"},
		},
		Refine: func(s *jsonschema.Schema) {
			s.Properties["action"].Enum = anySlice(queryClusterActions)
			s.Properties["kind"].Enum = anySlice(command.AIReadableKinds)
			s.Properties["tail_lines"].Minimum = ptr(1.0)
			s.Properties["tail_lines"].Maximum = ptr(float64(maxTailLines))
		},
		Handler: func(ctx context.Context, clusterID string, p queryClusterParams) (string, error) {
			if err := command.CheckAINamespace(command.SourceAI, p.Namespace); err != nil {
				return "", fmt.Errorf("%w：%v", toolkit.ErrInvalidParams, err)
			}
			inv, _ := toolkit.InvocationFrom(ctx)
			var hidden testtools.List
			if inv != nil {
				hidden = inv.Hidden
			}
			// 名单里的命名空间本身：与查不到同样的回答（列表与事件里的由 Agent 按随指令带去的名单去掉）
			if p.Kind == "Namespace" && hidden.HasNamespace(p.Name) {
				return "", fmt.Errorf("%w：Namespace %s", toolkit.ErrNotFound, p.Name)
			}
			if p.Action == "describe" && p.Kind == "ConfigMap" {
				return describeConfigMap(ctx, d, clusterID, p)
			}
			read := func(p queryClusterParams) (string, error) { return readCluster(ctx, d, clusterID, p, hidden) }
			if p.Action == "describe" && slices.Contains(workloadDescribeKinds, p.Kind) {
				return describeWorkload(ctx, d, clusterID, p, hidden, read)
			}
			return read(p)
		},
	})
}

// readCluster 经 Agent 读一次：指令、收窄、Pod 的要点、查不到时的提示
func readCluster(ctx context.Context, d Deps, clusterID string, p queryClusterParams, hidden testtools.List) (string, error) {
	action, params, err := queryClusterCommand(p)
	if err != nil {
		return "", err
	}
	// 名单随动态查询带给 Agent：list / get_events 去掉名单里的行，各动作去掉命中前缀的注解
	if !hidden.IsEmpty() && action == command.ActionDynamic {
		params["hidden"] = hidden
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
	// get / describe 的原始对象在 runCommand 里已按名单收窄（终止信息的文字、last-applied 注解、测试工具名单里的注解）
	if err == nil && p.Kind == "Pod" && p.Action == "describe" {
		return describePod(out) // 要点里只有终止的原因与退出码
	}
	if errors.Is(err, toolkit.ErrNotFound) {
		err = withActualKindHint(err, d.Snapshots, clusterID, p, hidden)
	}
	return out, err
}

// describeConfigMap ConfigMap 的现状：调页面 ConfigMap 详情的同一个查询（键、每个键多大、谁在用、最近一次改动；不含内容，不经 Agent）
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
		// 与网页看 Pod 日志同一条指令（Agent 认 Previous）
		return command.ActionGetLogs, command.GetLogsParams{Container: p.Container, TailLines: int64(tail), Previous: p.Previous}.ToParams(), nil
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
// 结果按共用的名单再收窄一次（与 Agent 同一函数、幂等：旧版 Agent 没收窄的由这里兜住），去掉了什么记回 Invocation。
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
		return "", agentFailure(result)
	}
	out, narrowed, err := narrowForAI(req, result.Output)
	if err != nil {
		return "", err
	}
	if result.Narrowed != nil {
		narrowed = narrowed.Add(*result.Narrowed)
	}
	inv.RecordNarrowed(narrowed)
	return out, nil
}

// agentFailure Agent 执行失败 → 按结果的类型码归类的错误（⛔ 不比对错误文字）：
// 查不到对象、参数不合规退回给模型改了再来（链路记 not_found / invalid_params）；超时按超时；
// 其余（K8s 没权限、连不上、执行方拒绝、内部错误，以及旧版 Agent 不带类型码的）是工具真的出错
func agentFailure(result *command.Result) error {
	switch result.Code {
	case command.CodeNotFound:
		return fmt.Errorf("%w：%s", toolkit.ErrNotFound, result.Error)
	case command.CodeInvalidParams:
		return fmt.Errorf("%w：%s", toolkit.ErrInvalidParams, result.Error)
	case command.CodeTimeout:
		return fmt.Errorf("Agent 执行超时: %s: %w", result.Error, context.DeadlineExceeded)
	}
	return fmt.Errorf("执行失败: %s", result.Error)
}

// narrowForAI 按指令的动作对 Agent 的结果再收窄一次（command 包的名单与函数）：
// 动态查询 get / describe 的对象去掉不交给 AI 的字段；不带命名空间（或带了测试工具名单）的 get_events 去掉系统命名空间与名单的行；
// 带了测试工具名单的 get / describe / get_events 再去掉命中前缀的注解；日志搜索按属性名单收窄。
// list 的结果是 Agent 排好的表格（给人看的文字），不解析，只靠 Agent 那一道。收窄不了（形状不对）报错，⛔ 原样交出
func narrowForAI(req *model.CreateCommandRequest, out string) (string, command.Narrowing, error) {
	var n command.Narrowing
	var b []byte
	var err error
	switch req.Action {
	case command.ActionDynamic:
		verb, _ := req.Params["command"].(string)
		hidden, _ := req.Params["hidden"].(testtools.List)
		switch {
		case verb == "get" || verb == "describe":
			b, n.Fields, err = command.NarrowObjectForAI([]byte(out))
		case verb == "get_events" && (req.TargetNamespace == "" || !hidden.IsEmpty()):
			// Agent 已按同一份名单去过一遍；旧版 Agent 不认名单时由这里兜住
			b, n.Rows, err = command.FilterAIItems([]byte(out), hidden)
		default:
			return out, n, nil
		}
		if err == nil {
			// 测试工具名单里的注解：Agent 已按同一份名单去过一遍，旧版 Agent 不认时由这里兜住
			var dropped int
			b, dropped, err = command.DropHiddenAnnotations(b, hidden)
			n.Fields += dropped
		}
	case command.ActionQueryLogs:
		b, n.Attributes, err = command.NarrowLogResultForAI([]byte(out))
	default:
		return out, n, nil
	}
	if err != nil {
		return "", command.Narrowing{}, fmt.Errorf("按名单收窄 Agent 的结果失败: %w", err)
	}
	return string(b), n, nil
}

func anySlice(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func ptr[T any](v T) *T { return &v }
