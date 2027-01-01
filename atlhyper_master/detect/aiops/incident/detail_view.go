// atlhyper_master_v2/aiops/incident/detail_view.go
// 事件详情页的展示形态：关键证据（按信号类型去重）、结论的主证据。
//
// 全部是纯函数：输入库里的记录，输出给前端的结构化数据。文字由前端按 i18n 渲染，这里只给码与数值
package incident

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// SignalOf 指标名 → 信号类型
func SignalOf(metric string) string {
	if _, ok := model.ConditionMetricOf(metric); ok {
		return aiops.SignalAlertCondition // 告警条件的指标键（允许名单只在 model 里有一份）
	}
	switch {
	case strings.HasPrefix(metric, "runtime_") || strings.HasPrefix(metric, "db_pool_"):
		return aiops.SignalRuntime
	case metric == "container_anomaly":
		return aiops.SignalContainerCrash
	case metric == "job_failed":
		return aiops.SignalJobFailed
	case metric == aiops.MetricRolloutStuck:
		return aiops.SignalRolloutStuck
	case metric == aiops.MetricMemoryFilling:
		return aiops.SignalMemoryFilling
	case metric == aiops.MetricSustainedRequestDrop:
		return aiops.SignalRequestDrop
	case metric == aiops.MetricSustainedErrorLogs:
		return aiops.SignalLogErrors
	case metric == aiops.MetricNodeDown:
		return aiops.SignalNodeDown
	case metric == aiops.MetricPodNetwork:
		return aiops.SignalPodNetwork
	case metric == aiops.MetricDiskWrite:
		return aiops.SignalDiskSlow
	case metric == aiops.MetricEtcd:
		return aiops.SignalEtcd
	case metric == aiops.MetricDatastore:
		return aiops.SignalDatastore
	case metric == aiops.MetricClusterDNS:
		return aiops.SignalClusterDNS
	case metric == "deployment_impact" || metric == aiops.MetricNoPods:
		return aiops.SignalWorkloadUnavailable
	case metric == "critical_event":
		return aiops.SignalK8sEvent
	case metric == aiops.MetricAPMRequests:
		return aiops.SignalRequestVolume
	case metric == "restart_count" || metric == "max_container_restarts":
		return aiops.SignalRestarts
	case metric == "not_ready_containers" || metric == "is_running":
		return aiops.SignalNotReady
	case strings.HasSuffix(metric, "_pressure"):
		return aiops.SignalNodePressure
	case strings.HasPrefix(metric, "log_error"):
		return aiops.SignalLogErrors
	case strings.Contains(metric, "latency"):
		return aiops.SignalAPMLatency
	case strings.Contains(metric, "error_rate"):
		return aiops.SignalAPMErrors
	case strings.HasSuffix(metric, "_usage") || strings.HasPrefix(metric, "psi_"):
		return aiops.SignalResource
	default:
		return aiops.SignalOther
	}
}

// podUIDPattern K8s 事件原文里「pod 名_命名空间(UID)」中的 (UID) 部分：对读的人没有意义
var podUIDPattern = regexp.MustCompile(`\([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\)`)

// cleanSignalDetail 去掉原文里的 Pod UID 等噪音
func cleanSignalDetail(detail string) string {
	return strings.TrimSpace(podUIDPattern.ReplaceAllString(detail, ""))
}

// 原文由基线模块写出，再经 aiops.DescribeAnomaly 加上类别前缀（如「容器异常: 」「K8s 事件 」），按片段匹配而不是按开头
var (
	containerReason    = regexp.MustCompile(`容器 [^:]+: (\S+)`)           // 「容器 <名>: <原因>」
	unavailablePercent = regexp.MustCompile(`不可用 (\d+)%`)                // 「Deployment <ns>/<名> 不可用 <N>%」
	eventReason        = regexp.MustCompile(`(?:^|K8s 事件 )([A-Za-z]+):`) // 「<原因>: <消息>」
)

// signalReason 从原文里取出原因码 / 取值；取不到时为空串
func signalReason(signal, detail string) string {
	var pattern *regexp.Regexp
	switch signal {
	case aiops.SignalContainerCrash:
		pattern = containerReason
	case aiops.SignalWorkloadUnavailable:
		pattern = unavailablePercent
	case aiops.SignalK8sEvent:
		pattern = eventReason
	default:
		return ""
	}
	if match := pattern.FindStringSubmatch(detail); match != nil {
		return match[1]
	}
	return ""
}

// BuildEvidence 把（成员, 指标）粒度的信号记录按信号类型合并：
// 中招成员数去重、首次取最早、最近取最晚、次数相加、最高分取大、原文取最近的一条。按最高分从高到低
func BuildEvidence(signals []*database.AIOpsIncidentSignal) []aiops.IncidentEvidence {
	type group struct {
		evidence aiops.IncidentEvidence
		members  map[string]bool
		reason   string // 最近一条记录单独给的原因码
		worse    string // 「比平时差」那一条的原因码
	}
	groups := map[string]*group{}
	var order []string
	for _, s := range signals {
		signal := SignalOf(s.Metric)
		key := signal
		if signal == aiops.SignalAlertCondition {
			key = signal + "\x00" + s.Metric // 告警条件按指标分行：不同指标的条件是不同的证据
		}
		g, ok := groups[key]
		if !ok {
			g = &group{
				evidence: aiops.IncidentEvidence{Signal: signal, FirstSeen: s.FirstSeen, LastSeen: s.LastSeen, Detail: s.Detail, ModelDetail: s.ModelDetail},
				members:  map[string]bool{},
				reason:   s.Reason,
			}
			if signal == aiops.SignalAlertCondition {
				g.evidence.Reason = s.Metric
			}
			groups[key] = g
			order = append(order, key)
		}
		e := &g.evidence
		if usual := aiops.ParseWorseThanUsual(s.UsualJSON); usual != nil && (e.Usual == nil || usual.Since.Before(e.Usual.Since)) {
			e.Usual = usual // 同一类里既有「比平时差」又有硬线的：几个数与原因都留着；几个成员都有的取最早开始的
			g.worse = s.Reason
		}
		if memory := aiops.ParseMemoryFilling(s.MemoryJSON); memory != nil {
			e.Memory = memory
		}
		g.members[s.EntityKey] = true
		e.Hits += s.Hits
		if s.MaxScore > e.MaxScore {
			e.MaxScore = s.MaxScore
		}
		if s.FirstSeen.Before(e.FirstSeen) {
			e.FirstSeen = s.FirstSeen
		}
		if s.LastSeen.After(e.LastSeen) {
			e.LastSeen, e.Detail, e.ModelDetail = s.LastSeen, s.Detail, s.ModelDetail
			g.reason = s.Reason
		}
	}

	result := make([]aiops.IncidentEvidence, 0, len(order))
	for _, key := range order {
		g := groups[key]
		e := g.evidence
		e.AffectedMembers = len(g.members)
		e.Detail = cleanSignalDetail(e.Detail)
		if e.ModelDetail != "" {
			e.ModelDetail = cleanSignalDetail(e.ModelDetail)
		}
		switch {
		case e.Signal == aiops.SignalAlertCondition:
		case e.Usual != nil:
			e.Reason = g.worse
		case g.reason != "":
			e.Reason = g.reason
		default:
			e.Reason = signalReason(e.Signal, e.Detail) // 没有单独记原因码的旧记录
		}
		result = append(result, e)
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].MaxScore != result[j].MaxScore {
			return result[i].MaxScore > result[j].MaxScore
		}
		return result[i].AffectedMembers > result[j].AffectedMembers
	})
	return result
}

// propagationOnlyDetail 领头实体没有本地信号时「异常检测」时间线的原文（写与读都用它）
const propagationOnlyDetail = "无本地异常信号（风险由依赖传播）"

// BuildEvidenceStatus 证据的情况：有证据；没有证据时按时间线里的检测记录区分
// 「只有依赖传播」（检测记录全是传播）与「改版前的事件」（有本地信号的检测记录、或根本没有检测记录，但没有证据行）
func BuildEvidenceStatus(evidence []aiops.IncidentEvidence, timeline []*aiops.IncidentTimeline) string {
	if len(evidence) > 0 {
		return aiops.EvidenceRecorded
	}
	sawDetection := false
	for _, t := range timeline {
		if t.EventType != aiops.TimelineAnomalyDetected {
			continue
		}
		sawDetection = true
		if t.Detail != propagationOnlyDetail {
			return aiops.EvidenceNotRecorded
		}
	}
	if sawDetection {
		return aiops.EvidencePropagationOnly
	}
	return aiops.EvidenceNotRecorded
}

// causeSignals 说明「怎么坏的」的信号：结论里优先用它们，工作负载不可用作为影响跟在后面
var causeSignals = map[string]bool{aiops.SignalContainerCrash: true, aiops.SignalNotReady: true, aiops.SignalRestarts: true}

// stuckHeadline 有「发布卡住」、别的证据又都没说出容器怎么坏的（只是没就绪、副本不够）时，主证据用它；
// 已经看得出拉不到镜像、反复崩的照旧用那一条。没有时为 nil
func stuckHeadline(evidence []aiops.IncidentEvidence) *aiops.IncidentEvidence {
	var stuck *aiops.IncidentEvidence
	for i, e := range evidence {
		switch {
		case e.Signal == aiops.SignalRolloutStuck:
			stuck = &evidence[i]
		case e.Signal == aiops.SignalContainerCrash && e.Reason != "NotReady":
			return nil
		}
	}
	return stuck
}

// BuildHeadline 结论的素材：主证据取分数最高的一条，发布卡住见 stuckHeadline；
// 同时有「工作负载不可用」与「原因」类信号时，主证据换成原因、不可用比例作为影响带上。没有证据时为 nil
func BuildHeadline(evidence []aiops.IncidentEvidence, totalMembers int) *aiops.IncidentHeadline {
	if len(evidence) == 0 {
		return nil
	}
	var unavailable *int
	for _, e := range evidence {
		if e.Signal == aiops.SignalWorkloadUnavailable {
			if percent, err := strconv.Atoi(e.Reason); err == nil {
				unavailable = &percent
			}
			break
		}
	}
	if e := stuckHeadline(evidence); e != nil {
		return &aiops.IncidentHeadline{Signal: e.Signal, Reason: e.Reason, AffectedMembers: e.AffectedMembers, TotalMembers: totalMembers, UnavailablePercent: unavailable}
	}
	if unavailable != nil {
		for _, e := range evidence {
			if causeSignals[e.Signal] {
				return &aiops.IncidentHeadline{Signal: e.Signal, Reason: e.Reason, AffectedMembers: e.AffectedMembers,
					TotalMembers: totalMembers, UnavailablePercent: unavailable}
			}
		}
	}
	top := evidence[0]
	if top.Signal == aiops.SignalK8sEvent { // 容器自己的原因（拉不到镜像、起来就退出）比事件的名字（Failed、BackOff）说得清楚
		for _, e := range evidence {
			if e.Signal == aiops.SignalContainerCrash && e.Reason != "NotReady" {
				top = e
				break
			}
		}
	}
	return &aiops.IncidentHeadline{Signal: top.Signal, Reason: top.Reason, AffectedMembers: top.AffectedMembers, TotalMembers: totalMembers}
}
