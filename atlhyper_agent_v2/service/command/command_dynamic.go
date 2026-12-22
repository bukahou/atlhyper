// command_dynamic.go 动态查询：按资源种类拼出 API 路径，取回后去掉 managedFields，列表换成摘要。

package command

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

// handleDynamic 处理 AI 动态查询指令
//
// 将 AI 的高级语义 (command + kind) 翻译为 K8s API 路径，
// 通过 GenericRepository.Execute 执行只读 GET 请求。
//
// Params 格式:
//   - command: get / list / describe / get_events
//   - kind: Pod / Deployment / Node / ...
//   - label_selector: 标签过滤 (list 时使用)
//   - involved_kind: 事件关联资源类型 (get_events 时使用)
//   - involved_name: 事件关联资源名称 (get_events 时使用)
//
// 动态查询只有来源 AI 能发（command.CheckSource）：结果按 command 包的名单收窄（aiscope.go）——
// get / describe 的对象去掉 last-applied 注解与容器终止信息的文字；list / get_events 去掉系统命名空间（与指令带来的测试工具名单）的行；
// 指令带来的名单里有注解前缀时，各动作的结果都去掉命中的注解。
// 返回去掉了什么（只计数）
func (s *commandService) handleDynamic(ctx context.Context, cmd *command.Command) (string, command.Narrowing, error) {
	var narrowed command.Narrowing
	var params struct {
		Command       string `json:"command"`
		Kind          string `json:"kind"`
		LabelSelector string `json:"label_selector"`
		InvolvedKind  string `json:"involved_kind"`
		InvolvedName  string `json:"involved_name"`
		// Hidden Master 的测试工具名单（只在交给 Master 自己的 AI 时带）：list / get_events 的结果再去掉这些行，各动作的结果去掉命中的注解
		Hidden testtools.List `json:"hidden"`
	}
	if err := s.parseParams(cmd.Params, &params); err != nil {
		return "", narrowed, fmt.Errorf("%w: dynamic params: %v", errInvalidParams, err)
	}

	if params.Command == "" {
		return "", narrowed, fmt.Errorf("%w: command is required in params", errInvalidParams)
	}
	if params.Kind == "" && params.Command != "get_events" {
		return "", narrowed, fmt.Errorf("%w: kind is required in params", errInvalidParams)
	}

	// 构建 API 路径
	path, err := buildAPIPath(params.Command, params.Kind, cmd.Namespace, cmd.Name)
	if err != nil {
		return "", narrowed, fmt.Errorf("%w: build API path: %v", errInvalidParams, err)
	}

	// 构建查询参数
	query := map[string]string{}
	if params.LabelSelector != "" {
		query["labelSelector"] = params.LabelSelector
	}
	if params.Command == "get_events" {
		if fs := buildEventFieldSelector(params.InvolvedKind, params.InvolvedName); fs != "" {
			query["fieldSelector"] = fs
		}
	}

	// list 类请求强制限制返回数量
	if params.Command == "list" || params.Command == "get_events" {
		if _, hasLimit := query["limit"]; !hasLimit {
			query["limit"] = "200"
		}
	}

	// 执行查询
	resp, err := s.genericRepo.Execute(ctx, &model.DynamicRequest{
		Path:  path,
		Query: query,
	})
	if err != nil {
		return "", narrowed, fmt.Errorf("execute dynamic query: %w", err)
	}

	// HTTP 4xx/5xx 视为错误（按状态码归类：404 = 查不到对象）
	if resp.StatusCode >= 400 {
		return "", narrowed, &apiStatusError{status: resp.StatusCode, body: string(resp.Body)}
	}

	out := resp.Body
	switch params.Command {
	case "list", "get_events":
		// 不带命名空间时去掉系统命名空间的行（带了命名空间的，查询本身只在那个命名空间里）；
		// 带了测试工具名单时不论带不带命名空间都过一遍（事件按来源判，不看所在命名空间）
		if cmd.Namespace == "" || !params.Hidden.IsEmpty() {
			if out, narrowed.Rows, err = command.FilterAIItems(out, params.Hidden); err != nil {
				return "", command.Narrowing{}, fmt.Errorf("narrow dynamic list: %w", err)
			}
		}
	case "get", "describe":
		if out, narrowed.Fields, err = command.NarrowObjectForAI(out); err != nil {
			return "", command.Narrowing{}, fmt.Errorf("narrow dynamic object: %w", err)
		}
	}
	// 名单里的注解前缀：对象与列表里命中的注解去掉（排表格之前；名单没有注解前缀时原样）
	var annotations int
	if out, annotations, err = command.DropHiddenAnnotations(out, params.Hidden); err != nil {
		return "", command.Narrowing{}, fmt.Errorf("narrow dynamic annotations: %w", err)
	}
	narrowed.Fields += annotations

	// list 转为表格摘要（大幅压缩体积）
	if params.Command == "list" {
		return summarizeList(stripManagedFields(out)), narrowed, nil
	}
	// 其他情况: 保留完整 JSON（去 managedFields）
	return string(stripManagedFields(out)), narrowed, nil
}

// =============================================================================
// Dynamic 查询辅助 (AI 专用)
// =============================================================================

// resourceInfo K8s 资源的 API 路径信息
type resourceInfo struct {
	APIPrefix    string // "/api/v1" 或 "/apis/apps/v1" 等
	Resource     string // 复数小写: "pods", "deployments"
	ClusterScope bool   // 是否集群级资源 (无需 namespace)
}

// kindToResource Kind → API 路径映射表。也是动态查询（只给 AI）能读的资源类型的允许名单：
// ⛔ 不含 Secret —— Secret 内容只走专用的 get_secret 指令（有自己的权限与审计）
var kindToResource = map[string]resourceInfo{
	// Core API (/api/v1)
	"Pod":                   {"/api/v1", "pods", false},
	"Node":                  {"/api/v1", "nodes", true},
	"Service":               {"/api/v1", "services", false},
	"ConfigMap":             {"/api/v1", "configmaps", false},
	"Event":                 {"/api/v1", "events", false},
	"Namespace":             {"/api/v1", "namespaces", true},
	"PersistentVolume":      {"/api/v1", "persistentvolumes", true},
	"PersistentVolumeClaim": {"/api/v1", "persistentvolumeclaims", false},
	"ServiceAccount":        {"/api/v1", "serviceaccounts", false},
	"ResourceQuota":         {"/api/v1", "resourcequotas", false},
	"LimitRange":            {"/api/v1", "limitranges", false},
	"Endpoints":             {"/api/v1", "endpoints", false},
	// Apps API (/apis/apps/v1)
	"Deployment":  {"/apis/apps/v1", "deployments", false},
	"StatefulSet": {"/apis/apps/v1", "statefulsets", false},
	"DaemonSet":   {"/apis/apps/v1", "daemonsets", false},
	"ReplicaSet":  {"/apis/apps/v1", "replicasets", false},
	// Batch API (/apis/batch/v1)
	"Job":     {"/apis/batch/v1", "jobs", false},
	"CronJob": {"/apis/batch/v1", "cronjobs", false},
	// Networking API (/apis/networking.k8s.io/v1)
	"Ingress":       {"/apis/networking.k8s.io/v1", "ingresses", false},
	"NetworkPolicy": {"/apis/networking.k8s.io/v1", "networkpolicies", false},
	// Autoscaling API (/apis/autoscaling/v2)
	"HorizontalPodAutoscaler": {"/apis/autoscaling/v2", "horizontalpodautoscalers", false},
	"HPA":                     {"/apis/autoscaling/v2", "horizontalpodautoscalers", false},
}

// buildAPIPath 根据 command/kind/namespace/name 构建 K8s API 路径
func buildAPIPath(command, kind, namespace, name string) (string, error) {
	if command == "get_events" {
		kind = "Event"
	}

	info, ok := kindToResource[kind]
	if !ok {
		return "", fmt.Errorf("unsupported kind: %s", kind)
	}

	switch command {
	case "list", "get_events":
		if info.ClusterScope || namespace == "" {
			return fmt.Sprintf("%s/%s", info.APIPrefix, info.Resource), nil
		}
		return fmt.Sprintf("%s/namespaces/%s/%s", info.APIPrefix, namespace, info.Resource), nil

	case "get", "describe":
		if name == "" {
			return "", fmt.Errorf("name is required for %s", command)
		}
		if info.ClusterScope {
			return fmt.Sprintf("%s/%s/%s", info.APIPrefix, info.Resource, name), nil
		}
		if namespace == "" {
			return "", fmt.Errorf("namespace is required for %s %s", command, kind)
		}
		return fmt.Sprintf("%s/namespaces/%s/%s/%s", info.APIPrefix, namespace, info.Resource, name), nil

	default:
		return "", fmt.Errorf("unsupported command: %s", command)
	}
}

// stripManagedFields 从 K8s API 响应中移除 managedFields
// managedFields 仅用于 Server-Side Apply 冲突检测，对 AI 分析无用但占 30-60% 体积
func stripManagedFields(data []byte) []byte {
	var obj map[string]interface{}
	if err := json.Unmarshal(data, &obj); err != nil {
		return data // 非 JSON 原样返回
	}
	removeManagedFields(obj)
	result, err := json.Marshal(obj)
	if err != nil {
		return data
	}
	return result
}

// removeManagedFields 递归移除 metadata.managedFields
func removeManagedFields(obj interface{}) {
	switch v := obj.(type) {
	case map[string]interface{}:
		if meta, ok := v["metadata"].(map[string]interface{}); ok {
			delete(meta, "managedFields")
		}
		// 递归处理 items（list 返回的数组）
		if items, ok := v["items"].([]interface{}); ok {
			for _, item := range items {
				removeManagedFields(item)
			}
		}
	}
}

// buildEventFieldSelector 构建 Event 查询的 fieldSelector
func buildEventFieldSelector(involvedKind, involvedName string) string {
	var selectors []string
	if involvedKind != "" {
		selectors = append(selectors, "involvedObject.kind="+involvedKind)
	}
	if involvedName != "" {
		selectors = append(selectors, "involvedObject.name="+involvedName)
	}
	return strings.Join(selectors, ",")
}
