// log_params.go query_logs 的参数。

package command

import (
	"errors"
	"fmt"

	"AtlHyper/model_v3/apm"
	logmodel "AtlHyper/model_v3/log"
)

// QueryLogsParams query_logs 指令的参数
type QueryLogsParams struct {
	SubAction string `json:"sub_action,omitempty"` // 空 = 日志列表；histogram = 直方图
	TimeWindow
	Query   string `json:"query,omitempty"`
	Service string `json:"service,omitempty"`
	// Namespace 服务所在的命名空间（service.namespace，其次 k8s.namespace.name）
	Namespace string `json:"namespace,omitempty"`
	// Env 只要这个环境的（与链路同一个取法）；不给（nil）= 全部环境，给空串 = 只要没报环境的。旧版 Agent 不认这一项（按全部环境查）
	Env *string `json:"env,omitempty"`
	// EnvGroup 只要这一组环境的（apm.EnvGroupOf）；空 = 不按组筛。旧版 Station 不认这一项（按全部环境查）
	EnvGroup string `json:"env_group,omitempty"`
	Level    string `json:"level,omitempty"`
	Scope    string `json:"scope,omitempty"`
	TraceID  string `json:"trace_id,omitempty"`
	SpanID   string `json:"span_id,omitempty"`
	Limit    int    `json:"limit,omitempty"`
	Offset   int    `json:"offset,omitempty"`
	// HiddenNamespaces 不查这些命名空间的日志（测试工具名单；与 Namespace 同一取法），总数与条目都不含它们；空 = 不排除
	HiddenNamespaces []string `json:"hidden_namespaces,omitempty"`
	// Kind 要哪一类日志（LogKind*）；空 = 都要（旧版 Master 不带这一项）。旧版 Agent 不认这一项、照旧都给，
	// Master 按结果里有没有 containerLogs 看得出来
	Kind string `json:"kind,omitempty"`
	// 以下只给 hour_stats 用
	HourStatsParams
}

// ToParams 转成 Command.Params
func (p QueryLogsParams) ToParams() map[string]any { return toParams(p) }

// ReadsBody 这次查询看得到日志正文，或能逐个试出正文里有没有某个词（按关键词数条数）
func (p QueryLogsParams) ReadsBody() bool {
	return p.SubAction == LogsList || p.SubAction == LogsHistogram && p.Query != ""
}

// Validate 子动作与取值范围
func (p QueryLogsParams) Validate() error {
	switch {
	case p.SubAction == LogsHourStats:
		return p.HourStatsParams.validate(logHourParts, logmodel.HourPartCounts)
	case p.SubAction != LogsList && p.SubAction != LogsHistogram:
		return fmt.Errorf("未知的日志查询 sub_action: %q", p.SubAction)
	case p.HourStatsParams.given():
		return fmt.Errorf("parts / ranges / background 只给 %s", LogsHourStats)
	}
	if p.Kind != "" && p.Kind != LogKindAll && p.Kind != LogKindApp && p.Kind != LogKindContainer {
		return fmt.Errorf("kind 只能是 %s、%s 或 %s", LogKindAll, LogKindApp, LogKindContainer)
	}
	if p.Env != nil && len(*p.Env) > maxIDLength {
		return errors.New("env 不超过 128 个字符")
	}
	if p.EnvGroup != "" && !apm.ValidEnvGroup(p.EnvGroup) {
		return errEnvGroup
	}
	if p.Limit < 0 || p.Limit > MaxLogLimit {
		return fmt.Errorf("limit 须在 0–%d 之间，收到 %d", MaxLogLimit, p.Limit)
	}
	if p.Offset < 0 {
		return errors.New("offset 不能为负")
	}
	if p.Offset+p.Limit > MaxLogRows {
		return fmt.Errorf("最多往前翻到第 %d 条（offset + limit），收到 %d + %d", MaxLogRows, p.Offset, p.Limit)
	}
	if len(p.TraceID) > maxIDLength || len(p.SpanID) > maxIDLength {
		return errors.New("trace_id / span_id 不超过 128 个字符")
	}
	if len(p.Namespace) > maxNamespaceLength {
		return fmt.Errorf("namespace 不超过 %d 个字符", maxNamespaceLength)
	}
	return p.TimeWindow.Validate()
}
