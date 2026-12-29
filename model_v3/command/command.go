// Package command 定义 Master → Agent 指令模型
package command

import (
	"errors"
	"sort"
	"time"
)

// Command 操作指令（Master 下发给 Agent）
type Command struct {
	ID        string         `json:"id"`
	ClusterID string         `json:"clusterId"`
	Action    string         `json:"action"`
	Kind      string         `json:"kind,omitempty"`
	Namespace string         `json:"namespace,omitempty"`
	Name      string         `json:"name,omitempty"`
	Params    map[string]any `json:"params,omitempty"`
	Source    string         `json:"source,omitempty"`
	CreatedBy string         `json:"createdBy,omitempty"`
	CreatedAt time.Time      `json:"createdAt"`
	// Expect 写指令期望改的是哪一个对象（见 expect.go）；不带 = 不核对。放在顶层而不放进 Params：
	// 写指令的 Params 在执行方严格解析，多出的键会让旧版 Agent 整条拒绝；顶层多出的字段旧版 Agent 忽略
	Expect *TargetExpect `json:"expect,omitempty"`
}

// Result 指令执行结果（Agent 上报）
type Result struct {
	CommandID string `json:"commandId"`
	Success   bool   `json:"success"`
	Output    string `json:"output,omitempty"`
	Error     string `json:"error,omitempty"` // 原始错误：只进日志，⛔ 不返回给页面
	Code      string `json:"code,omitempty"`  // 失败类别（见 result_code.go）；旧版 Agent 不带
	// Narrowed 来源 AI 的结果执行方按名单去掉了什么（aiscope.go，只计数）；没去掉、来源不是 AI、旧版 Agent 都不带
	Narrowed *Narrowing `json:"narrowed,omitempty"`
	// Timing 时间花在哪；没发过查询的、旧版 Agent 不带
	Timing     *Timing       `json:"timing,omitempty"`
	ExecTime   time.Duration `json:"execTime,omitempty"`
	ExecutedAt time.Time     `json:"executedAt"`
}

// FinalStatus 这份结果落成哪种指令状态：写没写上分不清的是结果未知（可能已经执行），⛔ 不算失败
func (r *Result) FinalStatus() string {
	switch {
	case r.Success:
		return StatusSuccess
	case r.Code == CodeWriteUnverified:
		return StatusUnknown
	}
	return StatusFailed
}

// Status 指令状态查询
type Status struct {
	CommandID string  `json:"commandId"`
	ClusterID string  `json:"clusterId,omitempty"` // 指令所属的集群；回报结果时据此核对
	Action    string  `json:"-"`                   // 哪种动作：主控内部用（会改集群的结果先存下再唤醒等待方）
	Status    string  `json:"status"`
	Result    *Result `json:"result,omitempty"`
	// Issuer 下发者（与随指令给 Agent 的 CreatedBy 同一串）；早于记下发者的历史为空串
	Issuer     string     `json:"issuer"`
	CreatedAt  time.Time  `json:"createdAt"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// ErrNotOwnedByCluster 回报结果的集群不是这条指令所属的集群
var ErrNotOwnedByCluster = errors.New("指令不属于回报结果的集群")

// 指令状态常量
const (
	StatusPending = "pending"
	StatusRunning = "running"
	StatusSuccess = "success"
	StatusFailed  = "failed"
	StatusTimeout = "timeout"
	// StatusUnknown 结果未知：指令已交给 Agent（或主控重启前没确认有没有交出），执行结果没记下来——可能已经执行
	StatusUnknown = "unknown"
	// StatusRevoked 已撤回：Agent 取走之前撤掉的，没有执行。与「取走」（pending → running）竞争同一行历史，只有一个会成
	StatusRevoked = "revoked"
)

// NotExecuted 这个状态的指令确定没有交给 Agent（到时限没被取走、已撤回）：集群没有因它改动
func NotExecuted(status string) bool { return status == StatusTimeout || status == StatusRevoked }

// 指令动作常量
const (
	ActionScale       = "scale"
	ActionRestart     = "restart"
	ActionDelete      = "delete"
	ActionCordon      = "cordon"
	ActionUncordon    = "uncordon"
	ActionUpdateImage = "update_image"
	// ActionSetResources 改一个容器的 requests / limits（方案批准后下发）
	ActionSetResources = "set_resources"
	ActionGetLogs      = "get_logs"
	ActionGetConfigMap = "get_configmap"
	ActionGetSecret    = "get_secret"
	ActionDynamic      = "dynamic"

	// ClickHouse 查询动作
	ActionQueryTraces      = "query_traces"
	ActionQueryTraceDetail = "query_trace_detail"
	ActionQueryLogs        = "query_logs"
	ActionQueryMetrics     = "query_metrics"
	ActionQueryMachineLogs = "query_machine_logs" // 外面的机器的日志
	ActionQueryProbes      = "query_probes"       // 外部探测的结果（Agent 自己探测、经采集器写进 ClickHouse）

	// ActionCaptureProfile 连目标 Pod 名为 pprof 的端口抓一次剖析，原样交回（只读）
	ActionCaptureProfile = "capture_profile"

	// ActionCheckConformance 接入体检现查一个服务（链路里的服务名），交回它的结果（只读）
	ActionCheckConformance = "check_conformance"
)

// writeActions 会改动集群的动作；其余动作只读
var writeActions = map[string]bool{
	ActionScale:       true,
	ActionRestart:     true,
	ActionDelete:      true,
	ActionCordon:      true,
	ActionUncordon:    true,
	ActionUpdateImage: true,
	// 方案（A1）下发的改资源同样会改动集群，变更时间线要看得到
	ActionSetResources: true,
}

// IsWriteAction 这个动作会不会改动集群（变更时间线只收这些）
func IsWriteAction(action string) bool { return writeActions[action] }

// WriteActions 全部写动作，按名字排序
func WriteActions() []string {
	out := make([]string, 0, len(writeActions))
	for a := range writeActions {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}
