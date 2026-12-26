package command

import (
	"fmt"
	"time"

	"AtlHyper/model_v3/probe"
)

// 外部探测查询的子动作
const (
	ProbesLatest = "latest" // 默认：每个入口最近几次的结果、最近一次的耗时、证书到期
	ProbesBars   = "bars"   // 每个入口按时间分格的次数（页面上 24 小时的状态条）
	ProbesSeries = "series" // 一个入口按时间分格的次数与平均耗时
	// ProbesLastFailure 一个入口在这段时间里最近一次没打开的（按 expect 判；回 0 或 1 次）
	ProbesLastFailure = "last_failure"
	// ProbesFirstOpened 每个入口在这段时间里第一次打开成功（2xx 或 3xx）的时刻；没有打开成功过的不列
	ProbesFirstOpened = "first_opened"
)

// 取值范围（Agent 侧也按这些截断）
const (
	MaxProbeAttempts    = 20  // latest 每个入口最多回几次
	MinProbeBucket      = 60  // 秒
	MaxProbeBucketCount = 500 // 一次最多几格
	maxProbeHostLength  = 253 // DNS 名字的上限
	MaxProbeSince       = 8 * 24 * time.Hour
)

var probeSubActions = setOf(ProbesLatest, ProbesBars, ProbesSeries, ProbesLastFailure, ProbesFirstOpened)

var probeExpects = setOf(probe.Expect2xx, probe.Expect2xx3xx, probe.ExpectAnswered)

// QueryProbesParams query_probes 指令的参数
type QueryProbesParams struct {
	SubAction string `json:"sub_action,omitempty"` // 见 Probes* 常量；空 = latest
	TimeWindow
	Host          string `json:"host,omitempty"`           // series / last_failure 必填
	BucketSeconds int    `json:"bucket_seconds,omitempty"` // bars / series 必填
	Attempts      int    `json:"attempts,omitempty"`       // latest：每个入口回几次（0 = 1）
	// Expect last_failure：按哪种期望算打得开（probe.Expect*；空 = 默认）
	Expect string `json:"expect,omitempty"`
}

// Action 子动作（空按默认）
func (p QueryProbesParams) Action() string {
	if p.SubAction == "" {
		return ProbesLatest
	}
	return p.SubAction
}

// SinceOr since 换成时长；没给时用 def
func (p QueryProbesParams) SinceOr(def time.Duration) time.Duration { return p.TimeWindow.SinceOr(def) }

// ToParams 转成 Command.Params
func (p QueryProbesParams) ToParams() map[string]any { return toParams(p) }

// Validate 子动作、必填项与取值范围（时间范围有上限：dev / prod 共用 ClickHouse）
func (p QueryProbesParams) Validate() error {
	action := p.Action()
	if !probeSubActions[action] {
		return fmt.Errorf("未知的探测查询 sub_action: %q", p.SubAction)
	}
	if len(p.Host) > maxProbeHostLength {
		return fmt.Errorf("host 不超过 %d 个字符", maxProbeHostLength)
	}
	if (action == ProbesSeries || action == ProbesLastFailure) && p.Host == "" {
		return fmt.Errorf("%s 须给出 host", action)
	}
	if p.Expect != "" && !probeExpects[p.Expect] {
		return fmt.Errorf("expect 只能是 %s / %s / %s", probe.Expect2xx, probe.Expect2xx3xx, probe.ExpectAnswered)
	}
	if p.Attempts < 0 || p.Attempts > MaxProbeAttempts {
		return fmt.Errorf("attempts 须在 0–%d 之间", MaxProbeAttempts)
	}
	if err := p.TimeWindow.validate(); err != nil {
		return err
	}
	if p.SinceOr(0) > MaxProbeSince {
		return fmt.Errorf("since 不超过 %s", MaxProbeSince)
	}
	if action == ProbesBars || action == ProbesSeries {
		if p.BucketSeconds < MinProbeBucket {
			return fmt.Errorf("%s 须给出 bucket_seconds（≥ %d）", action, MinProbeBucket)
		}
		if span := p.span(); int64(span/time.Second)/int64(p.BucketSeconds) > MaxProbeBucketCount {
			return fmt.Errorf("一次最多 %d 格", MaxProbeBucketCount)
		}
	}
	return nil
}

// span 这次要取多长：给了起止按起止，否则按 since（没给时 1 小时）
func (p QueryProbesParams) span() time.Duration {
	if p.StartTime != "" {
		start, _ := time.Parse(time.RFC3339Nano, p.StartTime) // 格式已由 TimeWindow.validate 核对
		end, _ := time.Parse(time.RFC3339Nano, p.EndTime)
		return end.Sub(start)
	}
	return p.SinceOr(time.Hour)
}
