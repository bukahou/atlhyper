package command

import (
	"errors"
	"fmt"
)

// 指令来源：由 Master 内部各条下发路径自己填写，⛔ 不取自请求参数
const (
	SourceWeb = "web" // Web 页面的操作与查询：每个动作有自己的接口，权限按接口（即按动作）声明
	SourceAI  = "ai"  // AI 工具调用：只许读
)

// ErrActionNotPermitted 动作不在允许名单里，或不允许由该来源发起
var ErrActionNotPermitted = errors.New("指令动作不允许由该来源发起")

// actionSources 每个动作允许由哪些来源发起。
//
// Master 下发前、Agent 执行前都按这同一份核对：名单外的动作、名单外的来源一律拒绝。
// 新增动作时在这里声明来源，⛔ 不在别处另写一份。
var actionSources = map[string][]string{
	ActionScale:       {SourceWeb},
	ActionRestart:     {SourceWeb},
	ActionDelete:      {SourceWeb},
	ActionUpdateImage: {SourceWeb},
	// 方案经批准后由 Master 代为下发，通道是 web（批准的人在方案与审计里）；3 档里 AtlHyper 自己批准的，指令历史另记来源 ai
	ActionSetResources: {SourceWeb},
	ActionCordon:       {SourceWeb},
	ActionUncordon:     {SourceWeb},

	ActionGetLogs:      {SourceWeb, SourceAI},
	ActionGetConfigMap: {SourceWeb, SourceAI},
	ActionGetSecret:    {SourceWeb},
	ActionDynamic:      {SourceAI}, // 动作本身只读：Agent 另按动词与资源类型的允许名单核对

	ActionQueryTraces:      {SourceWeb, SourceAI},
	ActionQueryTraceDetail: {SourceWeb, SourceAI}, // AI 在回答里画一条链路的瀑布图（show_figure）
	ActionQueryLogs:        {SourceWeb, SourceAI},
	ActionQueryMachineLogs: {SourceWeb, SourceAI},
	ActionQueryMetrics:     {SourceWeb},
	// 人在服务详情里点「抓一次剖析」（cluster.operate）；Agent 只连快照里那个 Pod 自己的剖析端口
	ActionCaptureProfile: {SourceWeb},
	ActionQueryProbes:    {SourceWeb}, // 页面与通知模块的检测，都由 Master 自己下发
	// 服务详情里点「立刻重查」（traces.read，主控按服务限频）
	ActionCheckConformance: {SourceWeb},
}

// refusedOnOwnWorkload 对 AtlHyper 自己的工作负载（cluster.IsOwnWorkload）不做的动作：能让它换成别的程序、或关掉它的。
// 重启、删 Pod、改资源换不掉程序，封锁节点不碰工作负载
var refusedOnOwnWorkload = map[string]bool{ActionUpdateImage: true, ActionScale: true}

// RefusedOnOwnWorkload 这个动作对 AtlHyper 自己的工作负载做不做：主控下发前、Station 写之前按这同一份核对
func RefusedOnOwnWorkload(action string) bool { return refusedOnOwnWorkload[action] }

// telemetryQueries 观测查询：只读、结果直接回给发起方
var telemetryQueries = map[string]bool{
	ActionQueryTraces:      true,
	ActionQueryTraceDetail: true,
	ActionQueryLogs:        true,
	ActionQueryMachineLogs: true,
	ActionQueryMetrics:     true,
	ActionQueryProbes:      true,
	ActionCheckConformance: true,
}

// IsTelemetryQuery 是不是观测查询（只读 ClickHouse 等、结果直接回给发起方）：
// 指令队列里排在操作后面、排着的条数有上限（见 intake/mq/contract）
func IsTelemetryQuery(action string) bool { return telemetryQueries[action] }

// QueryName 动作与子动作连起来的说法，如 query_traces.topology（链路的段名用；取值固定，不带条件）
func QueryName(action string, params map[string]any) string {
	if sub, ok := params["sub_action"].(string); ok && sub != "" {
		return action + "." + sub
	}
	return action
}

// RunsInParallel 能不能和别的指令同时在 Agent 上跑：只读的可以；会改集群的、名单外的一条一条做
func RunsInParallel(action string) bool { return IsValidAction(action) && !IsWriteAction(action) }

// RecordsHistory 这条指令是否写进指令历史。
// Web 发起的观测查询不写：它们只读、访客也能触发，写库会被刷到无限增长；
// 操作、内容读取（日志 / ConfigMap / Secret）、AI 发起的指令照常写。
func RecordsHistory(action, source string) bool {
	return !(source == SourceWeb && IsTelemetryQuery(action))
}

// IsValidAction 是否是名单里的动作
func IsValidAction(action string) bool {
	_, ok := actionSources[action]
	return ok
}

// CheckSource 核对动作是否允许由该来源发起
func CheckSource(action, source string) error {
	sources, ok := actionSources[action]
	if !ok {
		return fmt.Errorf("%w：未知动作 %q", ErrActionNotPermitted, action)
	}
	for _, allowed := range sources {
		if source == allowed {
			return nil
		}
	}
	return fmt.Errorf("%w：动作 %q 不允许由来源 %q 发起", ErrActionNotPermitted, action, source)
}
