// trace_params.go query_traces 与 query_trace_detail 的参数。

package command

import (
	"errors"
	"fmt"
	"regexp"
	"time"

	"AtlHyper/model_v3/apm"
)

// TraceSortDurationDesc 链路列表按耗时倒序；不填按时间倒序
const TraceSortDurationDesc = "duration_desc"

// QueryTracesParams query_traces 指令的参数
type QueryTracesParams struct {
	SubAction string `json:"sub_action,omitempty"` // 见 Trace* 常量；空 = list_traces
	TimeWindow
	Service string `json:"service,omitempty"`
	// Namespace service_series / list_traces / http_stats / db_stats / correlations / error_groups：只看这个命名空间里的服务（与服务列表同一个命名空间取法）；
	// 空 = 不分命名空间
	Namespace string `json:"namespace,omitempty"`
	// Env 与 Namespace 同几个子动作：只看这个环境（deployment.environment.name，旧名 deployment.environment）的；
	// 不给（nil）= 全部环境，给空串 = 只要没报环境的。旧版 Agent 不认这一项（按全部环境查）
	Env *string `json:"env,omitempty"`
	// EnvGroup list_traces / correlations：只看这一组环境的（apm.EnvGroupOf，production 也管着 prod 与没有写环境的）；空 = 不按组筛。
	// 旧版 Station 不认这一项（按全部环境查）
	EnvGroup string `json:"env_group,omitempty"`
	// Operation 接口（操作名）；operation_latency / operation_requests 必填
	Operation     string  `json:"operation,omitempty"`
	MinDurationMs float64 `json:"min_duration_ms,omitempty"`
	Limit         int     `json:"limit,omitempty"`
	Sort          string  `json:"sort,omitempty"` // 空 = 按时间倒序；duration_desc = 按耗时倒序
	StatusCode    string  `json:"status_code,omitempty"`
	// StatusClass list_traces：按一类 HTTP 状态码查（1xx–5xx），与 StatusCode 二选一
	StatusClass string `json:"status_class,omitempty"`
	Method      string `json:"method,omitempty"`
	Mode        string `json:"mode,omitempty"` // get_correlations：failure（默认）/ latency

	// 以下只给 error_groups 用
	// Group 为 true 时 Service + Operation + ErrorType + Peer 恰好指定一种错误（ErrorType 可以是空串 = 没有异常事件的那一种；
	// Peer 可以是空串 = 收请求一侧的段）
	Group        bool   `json:"group,omitempty"`
	ErrorType    string `json:"error_type,omitempty"`
	Peer         string `json:"peer,omitempty"`
	Class        string `json:"class,omitempty"`         // Group 时：错误的类别（apm.ErrorGroupKey.Class；空串 = 服务端的）
	Series       bool   `json:"series,omitempty"`        // 要每个分组的分桶次数
	BaselineDays int    `json:"baseline_days,omitempty"` // 再查过去几天同一时段的次数（0 = 不查）
	Samples      int    `json:"samples,omitempty"`       // 每个分组带几条样例（0 = 1 条）
	// StepSeconds 分桶的宽度（只在 group + series 时可给，告警条件回放按它数一段时间里的次数）；0 = 按时间范围自动定
	StepSeconds int `json:"step_seconds,omitempty"`
	// EventTypesOnly error_groups：错误类型只认 span 事件、不认同一段日志记录里的（第 4 版的分法），只与 group 一起给。
	// 按拆之前那一种（异常类型为空）回放次数时用；旧版 Agent 不认这一项（它本来就只认 span 事件）
	EventTypesOnly bool `json:"event_types_only,omitempty"`
	// TraceID genai_call / genai_content：哪一条链路
	TraceID string `json:"trace_id,omitempty"`
	// TZ genai_uses：按这个时区切天（IANA 名，如 Asia/Tokyo；空 = UTC）
	TZ string `json:"tz,omitempty"`
	// Agent / Entry genai_calls：只要一种用途的调用（二选一）。Agent = invoke_agent 段的智能体名；
	// Entry = 没有智能体名的调用里这个服务最早那一段的名字
	Agent string `json:"agent,omitempty"`
	Entry string `json:"entry,omitempty"`
	// NoRequests error_groups：不要各服务的入口请求数（主控自己有）；旧版 Agent 不认，照样带
	NoRequests bool `json:"no_requests,omitempty"`
	// 以下只给 operation_requests 用
	TraceOperationParams
	// 以下只给 hour_stats 用
	HourStatsParams
}

// TraceStatusClasses 链路列表能按哪几类 HTTP 状态码查
var TraceStatusClasses = map[string]bool{"1xx": true, "2xx": true, "3xx": true, "4xx": true, "5xx": true}

// tzName IANA 时区名的写法（字母、数字、_ + - /，最多 64 个字符）：执行方把它作为参数交给 ClickHouse 的 toDate
var tzName = regexp.MustCompile(`^[A-Za-z0-9_+\-/]{1,64}$`)

// Scope 按服务筛时的命名空间与环境
func (p QueryTracesParams) Scope() apm.ServiceScope {
	return apm.ServiceScope{Namespace: p.Namespace, Env: p.Env, EnvGroup: p.EnvGroup}
}

// Action 子动作（空按默认）
func (p QueryTracesParams) Action() string {
	if p.SubAction == "" {
		return TraceListTraces
	}
	return p.SubAction
}

// ToParams 转成 Command.Params
func (p QueryTracesParams) ToParams() map[string]any { return toParams(p) }

// Validate 子动作、各子动作的必填项与取值范围
func (p QueryTracesParams) Validate() error {
	action := p.Action()
	if !traceSubActions[action] {
		return fmt.Errorf("未知的链路查询 sub_action: %q", p.SubAction)
	}
	if tracesNeedService[action] && p.Service == "" {
		return fmt.Errorf("%s 须给出 service", action)
	}
	if tracesNeedTraceID[action] && p.TraceID == "" {
		return fmt.Errorf("%s 须给出 trace_id", action)
	}
	if len(p.TraceID) > maxIDLength {
		return errors.New("trace_id 不超过 128 个字符")
	}
	if p.Env != nil && len(*p.Env) > maxIDLength {
		return errors.New("env 不超过 128 个字符")
	}
	if p.EnvGroup != "" && !apm.ValidEnvGroup(p.EnvGroup) {
		return errEnvGroup
	}
	if p.Limit < 0 || p.Limit > MaxTraceLimit {
		return fmt.Errorf("limit 须在 0–%d 之间，收到 %d", MaxTraceLimit, p.Limit)
	}
	if p.MinDurationMs < 0 {
		return errors.New("min_duration_ms 不能为负")
	}
	if !correlationModes[p.Mode] {
		return fmt.Errorf("未知的 mode: %q", p.Mode)
	}
	if !traceSorts[p.Sort] {
		return fmt.Errorf("未知的 sort: %q", p.Sort)
	}
	if err := p.TimeWindow.validate(); err != nil {
		return err
	}
	if err := p.validateOperation(action); err != nil {
		return err
	}
	if action == TraceHourStats {
		return p.HourStatsParams.validate(traceHourParts, apm.HourPartCounts)
	} else if p.HourStatsParams.given() {
		return fmt.Errorf("parts / ranges / background 只给 %s", TraceHourStats)
	}
	if p.TZ != "" && (action != TraceGenAIUses || !tzName.MatchString(p.TZ)) {
		return fmt.Errorf("tz 只给 %s、要是 IANA 时区名，收到 %q", TraceGenAIUses, p.TZ)
	}
	if p.StatusClass != "" {
		switch {
		case !TraceStatusClasses[p.StatusClass]:
			return fmt.Errorf("status_class 只能是 1xx–5xx，收到 %q", p.StatusClass)
		case p.StatusCode != "":
			return errors.New("status_code 与 status_class 只能给一个")
		case action != TraceListTraces:
			return fmt.Errorf("status_class 只给 %s", TraceListTraces)
		}
	}
	if p.Agent != "" || p.Entry != "" {
		switch {
		case action != TraceGenAICalls:
			return fmt.Errorf("agent / entry 只给 %s", TraceGenAICalls)
		case p.Agent != "" && p.Entry != "":
			return errors.New("agent 与 entry 只能给一个")
		case len(p.Agent) > maxUseNameLength || len(p.Entry) > maxUseNameLength:
			return fmt.Errorf("agent / entry 不超过 %d 个字节", maxUseNameLength)
		}
	}
	if err := p.validateTraceStep(action); err != nil {
		return err
	}
	if action == TraceErrorGroups {
		return p.validateErrorGroups()
	}
	return nil
}

// validateErrorGroups error_groups 只认起止时间（分桶与「同一时段」要对齐到确定的时刻），最多 7 天
func (p QueryTracesParams) validateErrorGroups() error {
	if p.StartTime == "" {
		return errors.New("error_groups 须给出 start_time 与 end_time")
	}
	start, _ := time.Parse(time.RFC3339Nano, p.StartTime) // 格式已由 TimeWindow.validate 核对
	end, _ := time.Parse(time.RFC3339Nano, p.EndTime)
	if end.Sub(start) > MaxErrorGroupsWindow {
		return fmt.Errorf("error_groups 的时间范围最多 %s", MaxErrorGroupsWindow)
	}
	if p.Group && (p.Service == "" || p.Operation == "") {
		return errors.New("group 须同时给出 service 与 operation")
	}
	if p.BaselineDays < 0 || p.BaselineDays > MaxErrorBaselineDays {
		return fmt.Errorf("baseline_days 须在 0–%d 之间，收到 %d", MaxErrorBaselineDays, p.BaselineDays)
	}
	if p.Samples < 0 || p.Samples > MaxErrorSamples {
		return fmt.Errorf("samples 须在 0–%d 之间，收到 %d", MaxErrorSamples, p.Samples)
	}
	if p.EventTypesOnly && !p.Group {
		return errors.New("event_types_only 只能与 group 一起给")
	}
	if p.StepSeconds != 0 {
		if !p.Group || !p.Series {
			return errors.New("step_seconds 只能与 group、series 一起给")
		}
		if p.StepSeconds < MinErrorStepSeconds || p.StepSeconds%MinErrorStepSeconds != 0 {
			return fmt.Errorf("step_seconds 须是 %d 的整数倍，收到 %d", MinErrorStepSeconds, p.StepSeconds)
		}
		if end.Sub(start)/(time.Duration(p.StepSeconds)*time.Second) > MaxErrorStepBuckets {
			return fmt.Errorf("按 step_seconds 分桶最多 %d 个", MaxErrorStepBuckets)
		}
	}
	return nil
}

// QueryTraceDetailParams query_trace_detail 指令的参数
type QueryTraceDetailParams struct {
	TraceID string `json:"trace_id"`
}

// ToParams 转成 Command.Params
func (p QueryTraceDetailParams) ToParams() map[string]any { return toParams(p) }

// Validate trace_id 必填
func (p QueryTraceDetailParams) Validate() error {
	if p.TraceID == "" || len(p.TraceID) > maxIDLength {
		return errors.New("trace_id 必填且不超过 128 个字符")
	}
	return nil
}
