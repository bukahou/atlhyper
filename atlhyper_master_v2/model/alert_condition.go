// atlhyper_master_v2/model/alert_condition.go
// 告警条件（A5）：用户定的线，过了线（并持续一段时间）就开立一起事件，之后和系统发现的事件走同一套流程
package model

import (
	"errors"
	"fmt"
	"math"
	"unicode/utf8"

	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/model_v3/command"
)

// 条件看什么：指标（快照里的当前值）、从外面探测（S1）、某一种错误（S4 的指纹）
const (
	ConditionSourceMetric     = "metric"
	ConditionSourceProbe      = "probe"
	ConditionSourceErrorGroup = "error_group"
)

// 看谁
const (
	ConditionTargetService    = "service"
	ConditionTargetPod        = "pod"
	ConditionTargetNode       = "node"
	ConditionTargetHost       = "host"        // 对外的域名（探测的对象）
	ConditionTargetErrorGroup = "error_group" // 一种错误（名字是指纹）
	ConditionTargetPVC        = "pvc"         // 存储卷（PVC）
)

// 过线的方向
const (
	ConditionOpAbove = "gt"
	ConditionOpBelow = "lt"
)

// 单位
const (
	UnitPercent = "percent"
	UnitMs      = "ms"
	UnitRPS     = "rps"
	UnitCelsius = "celsius"
	UnitCount   = "count"
	UnitDays    = "days"
)

// ConditionMetricSpec 一项能看的指标：从哪来、属于哪类对象、什么单位
type ConditionMetricSpec struct {
	Key        string `json:"key"`
	Source     string `json:"source"`
	TargetKind string `json:"targetKind"`
	Unit       string `json:"unit"`
	// WindowSeconds 数次数的一段时间（错误次数用）；0 = 看当前值
	WindowSeconds int `json:"windowSeconds,omitempty"`
}

// ConditionMetrics 条件能看的指标（允许名单，只在这里有一份；规格的枚举与它一致，判断与「现在」一列按它取值）
var ConditionMetrics = []ConditionMetricSpec{
	{Key: "service.error_rate", Source: ConditionSourceMetric, TargetKind: ConditionTargetService, Unit: UnitPercent},
	{Key: "service.p95", Source: ConditionSourceMetric, TargetKind: ConditionTargetService, Unit: UnitMs},
	{Key: "service.rps", Source: ConditionSourceMetric, TargetKind: ConditionTargetService, Unit: UnitRPS},
	{Key: "pod.memory_limit_pct", Source: ConditionSourceMetric, TargetKind: ConditionTargetPod, Unit: UnitPercent},
	{Key: "pod.cpu_limit_pct", Source: ConditionSourceMetric, TargetKind: ConditionTargetPod, Unit: UnitPercent},
	{Key: "node.cpu", Source: ConditionSourceMetric, TargetKind: ConditionTargetNode, Unit: UnitPercent},
	{Key: "node.memory", Source: ConditionSourceMetric, TargetKind: ConditionTargetNode, Unit: UnitPercent},
	{Key: "node.disk", Source: ConditionSourceMetric, TargetKind: ConditionTargetNode, Unit: UnitPercent},
	{Key: "node.temperature", Source: ConditionSourceMetric, TargetKind: ConditionTargetNode, Unit: UnitCelsius},
	{Key: "pvc.usage_pct", Source: ConditionSourceMetric, TargetKind: ConditionTargetPVC, Unit: UnitPercent},
	{Key: "probe.consecutive_failures", Source: ConditionSourceProbe, TargetKind: ConditionTargetHost, Unit: UnitCount},
	{Key: "probe.cert_days_left", Source: ConditionSourceProbe, TargetKind: ConditionTargetHost, Unit: UnitDays},
	{Key: "error_group.count_5m", Source: ConditionSourceErrorGroup, TargetKind: ConditionTargetErrorGroup, Unit: UnitCount, WindowSeconds: 300},
	{Key: "error_group.count_15m", Source: ConditionSourceErrorGroup, TargetKind: ConditionTargetErrorGroup, Unit: UnitCount, WindowSeconds: 900},
	{Key: "error_group.count_1h", Source: ConditionSourceErrorGroup, TargetKind: ConditionTargetErrorGroup, Unit: UnitCount, WindowSeconds: 3600},
}

// ConditionMetricOf 指标的说明；不在允许名单里返回 false
func ConditionMetricOf(key string) (ConditionMetricSpec, bool) {
	for _, m := range ConditionMetrics {
		if m.Key == key {
			return m, true
		}
	}
	return ConditionMetricSpec{}, false
}

// ConditionForOptions 「持续多久才算」的可选值（秒）：0 = 马上
var ConditionForOptions = []int{0, 60, 300, 600, 1800}

// ConditionSeverities 条件能设的严重度
var ConditionSeverities = []string{severity.Medium, severity.High, severity.Critical}

// 一个集群最多几条条件、名字最长几个字
const (
	MaxConditionsPerCluster = 100
	maxConditionName        = 60
)

var (
	ErrConditionInvalid  = errors.New("条件不合格")
	ErrConditionNotFound = errors.New("没有这条条件")
	ErrConditionTooMany  = errors.New("条件太多")
)

// ConditionTarget 看谁
type ConditionTarget struct {
	Kind string `json:"kind"` // service / pod / node / host / error_group / pvc
	// Namespace service、pod、pvc 必填；node、host、error_group 为空
	Namespace string `json:"namespace"`
	// Name service：服务名（必填）；pod：工作负载名（空 = 命名空间里所有 Pod）；node：节点名（空 = 所有节点）；host：域名（必填）；error_group：错误的指纹（必填）；pvc：PVC 名（空 = 命名空间里所有）
	Name string `json:"name"`
	// Env 只对 service：只看这个环境（指向空串 = 只看没报环境的）；nil = 各环境都算（环境进服务身份之前存下的条件都是这样，照旧生效）
	Env *string `json:"env,omitempty"`
}

// maxConditionEnvLen 条件目标里环境名的上限（与 Agent 指令的 env 上限一致）
const maxConditionEnvLen = 128

// MatchesEnv 这个环境的服务算不算进条件：不带环境的条件各环境都算
func (t ConditionTarget) MatchesEnv(env string) bool { return t.Env == nil || *t.Env == env }

// ConditionThreshold 线在哪（单位由指标决定）
type ConditionThreshold struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
}

// ConditionCurrent 「现在」一列：最过线（或离线最近）的那个对象的值，离线还有多远
type ConditionCurrent struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
	// Ratio 值 / 线（低于线判断时为 线 / 值）：≥ 1 = 过线
	Ratio    float64 `json:"ratio"`
	Breached bool    `json:"breached"`
	// Entity 这个值是哪个对象的（实体键）；Matched 这条条件现在看到几个对象
	Entity  string `json:"entity"`
	Matched int    `json:"matched"`
}

// AlertCondition 一条告警条件（列表一行）
type AlertCondition struct {
	ID         string             `json:"id"`
	ClusterID  string             `json:"clusterId"`
	Name       string             `json:"name"`
	Source     string             `json:"source"`
	Target     ConditionTarget    `json:"target"`
	Metric     string             `json:"metric"`
	Op         string             `json:"op"`
	Threshold  ConditionThreshold `json:"threshold"`
	ForSeconds int                `json:"forSeconds"`
	Severity   string             `json:"severity"`
	Enabled    bool               `json:"enabled"`
	// Current 没有数据（对象不在、指标没采到）或没启用时为 null
	Current *ConditionCurrent `json:"current"`
	// IncidentID 这条条件开立、还没关闭的事件；没有为空串
	IncidentID string `json:"incidentId"`
	// Overlap 这个域名同时有同类的自带检测（探测条件才有；其余为 null）：同一个域名两边谁先过线谁开事件，另一边并进去
	Overlap *ConditionOverlap `json:"overlap"`
	// TargetError 盯的是一种错误时：库里记着的那一种（服务、操作、被调方、状态码、类型；Regrouped = 按旧分法记的、
	// 分法变了以后没再出现，读不到不是 0，要改盯它现在的种类）。不是错误条件、或库里已没有这一种时为 null
	TargetError *ConditionTargetError `json:"targetError"`
	CreatedBy   string                `json:"createdBy"`
	CreatedAt   string                `json:"createdAt"`
	UpdatedAt   string                `json:"updatedAt"`
}

// ConditionOverlap 与条件同类的自带检测：哪一项、此刻开没开
type ConditionOverlap struct {
	Detector DetectorKey `json:"detector"`
	Enabled  bool        `json:"enabled"`
}

// ConditionOverlapDetector 探测条件的指标对应哪项自带检测；不是探测条件时为空串
func ConditionOverlapDetector(metric string) DetectorKey {
	switch metric {
	case "probe.consecutive_failures":
		return DetectorProbeUnreachable
	case "probe.cert_days_left":
		return DetectorCertExpiring
	}
	return ""
}

// ConditionOptions 新建 / 修改时的可选项（业务参数由后端给）
type ConditionOptions struct {
	Metrics    []ConditionMetricSpec `json:"metrics"`
	ForSeconds []int                 `json:"forSeconds"`
	Severities []string              `json:"severities"`
}

// ConditionList 列表与可选项
type ConditionList struct {
	Conditions []*AlertCondition `json:"conditions"`
	Options    ConditionOptions  `json:"options"`
	// Services 新建服务类条件时「看哪个服务」的选项（这个集群最近一小时链路里的服务）；没有快照时为空数组
	Services []ConditionServiceOption `json:"services"`
}

// ConditionServiceOption 一个服务选项：链路里的服务名（服务类条件按它读数）与它背后的工作负载
type ConditionServiceOption struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// Workload 背后的工作负载「类型/名字」（K8s 里的名字，可能与链路名不同）；认不出时为空串
	Workload string `json:"workload"`
	// Environments 这个服务有两个以上环境时的环境选项（空串 = 未标环境，排最后）；只有一个环境时为空数组（不用选）
	Environments []string `json:"environments"`
}

// ConditionOptionsNow 可选项（列表接口带上）
func ConditionOptionsNow() ConditionOptions {
	return ConditionOptions{Metrics: ConditionMetrics, ForSeconds: ConditionForOptions, Severities: ConditionSeverities}
}

// ConditionFire 回放里的一次触发
type ConditionFire struct {
	At              string `json:"at"`              // 开始过线的时刻（UTC 的 RFC 3339）
	DurationSeconds int    `json:"durationSeconds"` // 连续过线多久
}

// ConditionPreview 照这条条件回放过去 7 天会触发几次
type ConditionPreview struct {
	// Supported 这类指标有没有历史可回放；不能回放时 UnsupportedReason 说为什么
	Supported         bool            `json:"supported"`
	UnsupportedReason string          `json:"unsupportedReason,omitempty"`
	Fires             []ConditionFire `json:"fires"`
	// FireCount 一共触发几次（Fires 最多列 MaxPreviewFires 条）
	FireCount int `json:"fireCount"`
	// EvaluatedPoints 判了多少个时间点；StepSeconds 每个点代表多长（历史按这个粒度取平均，比实时的判断粗）
	EvaluatedPoints int `json:"evaluatedPoints"`
	StepSeconds     int `json:"stepSeconds"`
	// DaysBack 回放多少天
	DaysBack int `json:"daysBack"`
	// DataFrom 历史没有这么多天时，最早的数据是什么时候（RFC 3339）：只回放了从那时起的，不能说成「过去这几天一次都不会触发」。
	// 够长、或一个点都没有（EvaluatedPoints 为 0）时没有
	DataFrom *string `json:"dataFrom,omitempty"`
}

// 回放不了的原因
const (
	PreviewNoPodHistory  = "pod_history"  // Pod 的历史要等采集器加上 kubelet 统计
	PreviewNoCertHistory = "cert_history" // 证书剩余天数只有最新一次，没有历史
)

// 回放的天数与列出的触发条数上限
const (
	PreviewDays     = 7
	MaxPreviewFires = 20
)

// ConditionInput 新建 / 修改的请求体（线的单位由指标决定，不由请求给）
type ConditionInput struct {
	ClusterID  string          `json:"clusterId"`
	Name       string          `json:"name"`
	Source     string          `json:"source"`
	Target     ConditionTarget `json:"target"`
	Metric     string          `json:"metric"`
	Op         string          `json:"op"`
	Threshold  *float64        `json:"threshold"`
	ForSeconds *int            `json:"forSeconds"`
	Severity   string          `json:"severity"`
	Enabled    *bool           `json:"enabled"`
}

// Validate 每一项都按允许名单判；缺字段不落成零值
func (in ConditionInput) Validate() error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w：%s", ErrConditionInvalid, fmt.Sprintf(format, a...))
	}
	if in.ClusterID == "" {
		return bad("缺少 clusterId")
	}
	if n := utf8.RuneCountInString(in.Name); n == 0 || n > maxConditionName {
		return bad("名称要 1–%d 个字", maxConditionName)
	}
	spec, ok := ConditionMetricOf(in.Metric)
	if !ok {
		return bad("不认识的指标 %q", in.Metric)
	}
	if in.Source != spec.Source {
		return bad("指标 %s 的 source 是 %s", in.Metric, spec.Source)
	}
	if in.Target.Kind != spec.TargetKind {
		return bad("指标 %s 只能看 %s", in.Metric, spec.TargetKind)
	}
	if in.Target.Env != nil && in.Target.Kind != ConditionTargetService {
		return bad("只有服务的条件能带环境")
	}
	switch in.Target.Kind {
	case ConditionTargetService:
		if in.Target.Namespace == "" || in.Target.Name == "" {
			return bad("服务要给命名空间和名字")
		}
		if in.Target.Env != nil && len(*in.Target.Env) > maxConditionEnvLen {
			return bad("环境名太长")
		}
	case ConditionTargetPod:
		if in.Target.Namespace == "" {
			return bad("Pod 要给命名空间")
		}
	case ConditionTargetPVC:
		if in.Target.Namespace == "" {
			return bad("存储卷要给命名空间")
		}
	case ConditionTargetNode:
		if in.Target.Namespace != "" {
			return bad("节点没有命名空间")
		}
	case ConditionTargetHost:
		if in.Target.Namespace != "" || in.Target.Name == "" {
			return bad("域名要给名字、不带命名空间")
		}
	case ConditionTargetErrorGroup:
		if in.Target.Namespace != "" || !ValidErrorFingerprint(in.Target.Name) {
			return bad("错误要给指纹（16 位十六进制）、不带命名空间")
		}
	}
	if err := command.ValidateTarget(in.Target.Namespace, in.Target.Name); err != nil {
		return bad("%v", err)
	}
	if in.Op != ConditionOpAbove && in.Op != ConditionOpBelow {
		return bad("op 只能是 gt 或 lt")
	}
	if in.Threshold == nil || math.IsNaN(*in.Threshold) || math.IsInf(*in.Threshold, 0) || *in.Threshold < 0 {
		return bad("线要是不小于 0 的数")
	}
	if spec.Unit == UnitPercent && *in.Threshold > 100 {
		return bad("百分比不能超过 100")
	}
	if in.ForSeconds == nil || !containsInt(ConditionForOptions, *in.ForSeconds) {
		return bad("持续多久只能是 %v 秒之一", ConditionForOptions)
	}
	if !contains(ConditionSeverities, in.Severity) {
		return bad("严重度只能是 %v 之一", ConditionSeverities)
	}
	if in.Enabled == nil {
		return bad("缺少 enabled")
	}
	return nil
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ConditionBreached 一个值过没过线（判断、回放与「现在」一列共用）
func ConditionBreached(op string, value, threshold float64) bool {
	if op == ConditionOpBelow {
		return value < threshold
	}
	return value > threshold
}

// ConditionValueText 值带单位（时间线与通知里的中文写法；页面上的写法由前端按单位出）
func ConditionValueText(v float64, unit string) string {
	switch unit {
	case UnitPercent:
		return fmt.Sprintf("%.1f%%", v)
	case UnitMs:
		return fmt.Sprintf("%.0f ms", v)
	case UnitRPS:
		return fmt.Sprintf("%.2f 次/秒", v)
	case UnitCelsius:
		return fmt.Sprintf("%.1f ℃", v)
	case UnitCount:
		return fmt.Sprintf("%.0f 次", v)
	case UnitDays:
		return fmt.Sprintf("%.0f 天", v)
	}
	return fmt.Sprintf("%g", v)
}

// maxConditionRatio 离线距离的上限（分母为 0 时也给有限值：JSON 写不出无穷大）
const maxConditionRatio = 10

// ConditionRatio 离线还有多远：值 / 线（低于线判断时为 线 / 值）；≥ 1 = 到线或过线，最大 10
func ConditionRatio(op string, value, threshold float64) float64 {
	num, den := value, threshold
	if op == ConditionOpBelow {
		num, den = threshold, value
	}
	switch {
	case den <= 0 && num > 0:
		return maxConditionRatio
	case den <= 0:
		return 0
	}
	return math.Min(num/den, maxConditionRatio)
}
