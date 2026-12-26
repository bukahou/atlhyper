package cluster

import (
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/log"
)

// ServiceMinutes 各服务每一分钟自己的数，随快照上报、只给检测用：服务统计与日志概要原样给页面，不带着它。
// 各服务最近的一分钟到查的那一刻还没过完
type ServiceMinutes struct {
	// At 请求数、失败数、耗时查到哪一刻为止；LogsAt 错误日志查到哪一刻为止（Agent 的钟）
	At     time.Time         `json:"at,omitzero"`
	LogsAt time.Time         `json:"logsAt,omitzero"`
	List   []MinutesOfOne    `json:"list,omitempty"`
	Logs   []LogMinutesOfOne `json:"logs,omitempty"`
	// Calls 各服务调数据库、集群外面的地址；CallsAt 查到哪一刻为止。旧版 Agent 不带
	Calls   []apm.CallMinutes `json:"calls,omitempty"`
	CallsAt time.Time         `json:"callsAt,omitzero"`
}

// MinutesOfOne 一个服务（命名空间，服务名，环境）每一分钟的请求
type MinutesOfOne struct {
	Namespace   string            `json:"ns,omitempty"`
	Name        string            `json:"name"`
	Environment string            `json:"env,omitempty"`
	Minutes     []apm.MinuteStats `json:"m"`
}

// LogMinutesOfOne 一个服务每一分钟的错误日志条数
type LogMinutesOfOne struct {
	Namespace   string            `json:"ns,omitempty"`
	Name        string            `json:"name"`
	Environment string            `json:"env,omitempty"`
	Minutes     []log.MinuteCount `json:"m"`
}

// PackMinutes 上报之前：把服务统计、日志概要的各行带着的每分钟的数收进 ServiceMinutes
func (o *OTelSnapshot) PackMinutes() {
	out := ServiceMinutes{}
	for i := range o.APMServices {
		if s := &o.APMServices[i]; len(s.Minutes) > 0 {
			out.At = o.APMServicesAt
			out.List = append(out.List, MinutesOfOne{s.Namespace, s.Name, s.Environment, s.Minutes})
		}
	}
	if o.LogsSummary != nil {
		out.LogsAt = o.LogsSummary.ServiceErrorsAt
		for _, e := range o.LogsSummary.ServiceErrors {
			if len(e.Minutes) > 0 {
				out.Logs = append(out.Logs, LogMinutesOfOne{e.Namespace, e.Service, e.Environment, e.Minutes})
			}
		}
	}
	if t := o.APMTopology; t != nil && len(t.CallMinutes) > 0 {
		out.Calls, out.CallsAt = t.CallMinutes, t.CallMinutesAt
	}
	if o.ServiceMinutes = &out; out.At.IsZero() && out.LogsAt.IsZero() && out.CallsAt.IsZero() {
		o.ServiceMinutes = nil
	}
}

// UnpackMinutes 收下之后：放回各行上，检测照行用；不带的（旧版 Agent）什么都不做
func (o *OTelSnapshot) UnpackMinutes() {
	if o == nil || o.ServiceMinutes == nil {
		return
	}
	in := o.ServiceMinutes
	o.APMServicesAt = in.At
	if o.APMTopology != nil {
		o.APMTopology.CallMinutes, o.APMTopology.CallMinutesAt = in.Calls, in.CallsAt
	}
	requests := make(map[apm.ServiceRef][]apm.MinuteStats, len(in.List))
	for _, one := range in.List {
		requests[apm.ServiceRef{Namespace: one.Namespace, Name: one.Name, Environment: one.Environment}] = one.Minutes
	}
	for i := range o.APMServices {
		o.APMServices[i].Minutes = requests[o.APMServices[i].Ref()]
	}
	if o.LogsSummary == nil {
		return
	}
	o.LogsSummary.ServiceErrorsAt = in.LogsAt
	logs := make(map[apm.ServiceRef][]log.MinuteCount, len(in.Logs))
	for _, one := range in.Logs {
		logs[apm.ServiceRef{Namespace: one.Namespace, Name: one.Name, Environment: one.Environment}] = one.Minutes
	}
	for i := range o.LogsSummary.ServiceErrors {
		e := &o.LogsSummary.ServiceErrors[i]
		e.Minutes = logs[apm.ServiceRef{Namespace: e.Namespace, Name: e.Service, Environment: e.Environment}]
	}
}
