// observe_freshness.go 信号新鲜度判定
//
// 判定放在 Master 而不是前端：「多久算陈旧」「是没流量还是采集挂了」都是业务判断，
// 前端只该渲染文案和颜色。
package query

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/loggap"
	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// LogGapReader 各集群日志平时最长的空档（loggap.Memory 满足）
type LogGapReader interface {
	UsualGap(clusterID string, now time.Time) loggap.Baseline
}

// ClockReader 看集群写的时刻时要加多少才是主控的时刻（clockdiff.Memory 满足）；两边的时钟差不到一分钟时为零
type ClockReader interface {
	ShiftOf(clusterID string) time.Duration
}

// TelemetryGapReader 各集群监控数据断没断、最后一条在什么时候（telemetrygap.Memory 满足）
type TelemetryGapReader interface {
	Current(clusterID string) (telemetrygap.State, bool)
}

// 各信号的陈旧阈值。
//
// metrics 是 Collector 主动拉取的（15 秒一轮），超过 5 分钟没数据只能是链路出问题；
// traces / logs / SLO 由请求触发，凌晨安静一小时完全正常，阈值放宽到 15 分钟，
// 而且超了也只是 idle 而非故障。
const (
	metricsStaleAfter = telemetrygap.StaleAfter
	eventStaleAfter   = 15 * time.Minute
	// K8s 快照多久没新的算断了：与方案观察同一个阈值
	k8sStaleAfter = cluster.SnapshotStaleAfter
	// clockSkewTolerance 数据时刻最多比主控现在晚多少仍算正常（节点时钟有对时，正常相差不到一秒；超过它是来源时钟异常）
	clockSkewTolerance = time.Minute
	// retentionSlack 最早的数据离保留期的边界多近算顶着边界（更早的是删掉的）：按天分区删、两条数据之间有空档，边界不是一条齐的线
	retentionSlack = time.Hour
)

// earliestReason 最早的数据之前为什么没有：离现在快到保留期那么久的是删掉了，否则是那时还没有数据。
// retention 是那张表自己的保留期（秒，0 = 不会删）；旧版 Agent 不报时按默认的保留期
func earliestReason(earliest, now time.Time, retention *int64) string {
	keep := command.TelemetryRetention
	if retention != nil {
		keep = time.Duration(*retention) * time.Second
	}
	if keep > 0 && now.Sub(earliest) >= keep-retentionSlack {
		return model.EarliestExpired
	}
	return model.EarliestStarted
}

// GetSignalFreshness 汇报各信号的数据新鲜度：指标 / 链路 / 日志（Agent 查 ClickHouse 得到）、
// SLO（SLO 时序里最近一个有流量的点）、K8s（快照的采集时间）。
//
// 快照缺失或旧版 Agent 未上报时，对应的项为 absent 而不是报错 ——
// 页面需要知道「查不到」，这本身就是有用的信息。
func (q *OTelQuery) GetSignalFreshness(ctx context.Context, clusterID string) (*model.FreshnessResponse, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var usual loggap.Baseline
	if q.logGaps != nil {
		usual = q.logGaps.UsualGap(clusterID, now)
	}
	var shift time.Duration
	if q.clocks != nil {
		shift = q.clocks.ShiftOf(clusterID) // 快照里的时刻是集群的钟：按它的钟判，写出去的换成主控的
	}
	resp := freshnessOf(snap, now.Add(-shift), usual)
	if q.telemetry != nil {
		if gap, ok := q.telemetry.Current(clusterID); ok && !gap.NeverRead {
			rememberLastMetric(resp, gap.There(gap.LastDataAt), now.Add(-shift))
		}
	}
	if shift != 0 {
		return shiftFreshness(resp, shift), nil
	}
	return resp, nil
}

// rememberLastMetric 存储还没就绪时 Station 说不出最后一条数据在什么时候：主控以前看到过的写上
func rememberLastMetric(resp *model.FreshnessResponse, at, now time.Time) {
	for i := range resp.Signals {
		if s := &resp.Signals[i]; s.Signal == "metrics" && s.Status == model.FreshnessStale && s.LastDataAt == "" && !at.IsZero() {
			s.LastDataAt, s.LagSeconds = at.UTC().Format(time.RFC3339), int64(now.Sub(at).Seconds())
		}
	}
}

// signalKinds 各信号在快照里是哪一路（cluster.OTelSignal*）；K8s 不在里面
var signalKinds = map[string]string{"metrics": cluster.OTelSignalNodeMetrics, "traces": cluster.OTelSignalAPMServices,
	"logs": cluster.OTelSignalLogs, "slo": cluster.OTelSignalIngressSLO}

// unreadSignals 这一轮查询失败的几路（cluster.OTelSignal*）→ 最后一次查到的时刻（一次都没查成过为零）
func unreadSignals(otel *cluster.OTelSnapshot) map[string]time.Time {
	out := map[string]time.Time{}
	if otel != nil {
		for _, k := range otel.StaleSignals {
			out[k.Kind] = k.LastSuccessAt
		}
	}
	return out
}

// shiftFreshness 响应里的各时刻换成主控的钟，并写上两边差多少
func shiftFreshness(resp *model.FreshnessResponse, shift time.Duration) *model.FreshnessResponse {
	moved := func(at string) string {
		t, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return at
		}
		return t.Add(shift).UTC().Format(time.RFC3339)
	}
	behind := int64(shift.Round(time.Second) / time.Second)
	resp.ClockBehindSeconds = &behind
	for _, at := range []*string{resp.EarliestAt, resp.Headline.At} {
		if at != nil {
			*at = moved(*at)
		}
	}
	shiftIntake(resp.Intake, moved)
	for i := range resp.Signals {
		s := &resp.Signals[i]
		s.LastDataAt = moved(s.LastDataAt)
		for j := range s.SilentServices {
			s.SilentServices[j].LastDataAt = moved(s.SilentServices[j].LastDataAt)
		}
	}
	return resp
}

// freshnessOf 按一份快照判各信号到 now 为止的新鲜度（snap 为 nil = 还没有快照）；usual 是这个集群日志平时最长的空档
func freshnessOf(snap *cluster.ClusterSnapshot, now time.Time, usual loggap.Baseline) *model.FreshnessResponse {
	var otel *cluster.OTelSnapshot
	if snap != nil {
		otel = snap.OTel
	}
	var f cluster.SignalFreshness
	if otel != nil && otel.Freshness != nil {
		f = *otel.Freshness
	}

	// 查不了的时候各信号的时刻也读不出来：按这一路最后一次查到的时刻算
	unread := unreadSignals(otel)
	lastAt := func(signal string, at time.Time) time.Time {
		if at.IsZero() {
			return unread[signalKinds[signal]]
		}
		return at
	}

	// 先判 metrics：它决定了另外几个由请求触发的信号「超时」该解释为没流量还是采集异常。
	// 它自己传 collectorHealthy=false —— metrics 是拉取式的，它超时没有「没人访问」
	// 这种解释，只能是链路出了问题。K8s 快照是定时推送的，同理。
	metrics := buildFreshnessItem("metrics", lastAt("metrics", f.MetricsAt), now, metricsStaleAfter, false)
	collectorHealthy := metrics.Status == model.FreshnessLive
	traces := buildFreshnessItem("traces", lastAt("traces", f.TracesAt), now, eventStaleAfter, collectorHealthy)
	var fetchedAt time.Time
	if snap != nil {
		fetchedAt = snap.FetchedAt
	}
	k8s := buildFreshnessItem("k8s", fetchedAt, now, k8sStaleAfter, false)

	headline := model.FreshnessHeadline{Status: k8s.Status}
	if k8s.LastDataAt != "" {
		at := k8s.LastDataAt
		headline.At = &at
	}
	var earliest *string
	reason := ""
	// 比主控现在还晚、超过容许的时钟偏差的最早时间是来源时钟异常，不当作保留期的下界
	if !f.EarliestAt.IsZero() && f.EarliestAt.Sub(now) <= clockSkewTolerance {
		e := f.EarliestAt.UTC().Format(time.RFC3339)
		earliest, reason = &e, earliestReason(f.EarliestAt, now, f.EarliestRetentionSeconds)
	}
	resp := &model.FreshnessResponse{
		EarliestAt: earliest, EarliestReason: reason,
		Signals: []model.SignalFreshnessItem{
			metrics,
			traces,
			logsFreshness(lastAt("logs", f.LogsAt), now, collectorHealthy, traces.Status == model.FreshnessLive, usual),
			buildFreshnessItem("slo", lastAt("slo", latestSLOTraffic(otel)), now, eventStaleAfter, collectorHealthy),
			k8s,
		},
		CollectorHealthy: collectorHealthy,
		Headline:         headline,
		Intake:           intakeOf(otel, now),
	}
	for i := range resp.Signals {
		s := &resp.Signals[i]
		if _, failed := unread[signalKinds[s.Signal]]; failed && s.Status == model.FreshnessAbsent {
			s.Status = model.FreshnessStale // 一次都没查成过：是查不了，不是从来没有过数据
		}
		if s.Signal != k8s.Signal && snap.TelemetryNotInstalled() {
			s.Status = model.FreshnessNotInstalled
		}
	}
	return resp
}

// latestSLOTraffic SLO 时序里最近一个有请求的点；没有时为零值（absent）
func latestSLOTraffic(otel *cluster.OTelSnapshot) time.Time {
	var at time.Time
	if otel == nil {
		return at
	}
	for _, ts := range otel.SLOTimeSeries {
		for _, p := range ts.Points {
			if p.RPS > 0 && p.Timestamp.After(at) {
				at = p.Timestamp
			}
		}
	}
	return at
}

// logsFreshness 日志的新鲜度：超时而链路还在来（有请求）时，比这个集群日志平时最长的空档（usual）还长才算断流（silent）；
// 在平时的空档以内是本来就少，与链路也停了一样是 idle。还没学满一个窗口（主控刚启动）时不判断流，也是 idle
func logsFreshness(at, now time.Time, collectorHealthy, tracesLive bool, usual loggap.Baseline) model.SignalFreshnessItem {
	item := buildFreshnessItem("logs", at, now, eventStaleAfter, collectorHealthy)
	if item.Status == model.FreshnessIdle && tracesLive && usual.Learned && now.Sub(at) > usual.MaxGap {
		item.Status = model.FreshnessSilent
	}
	if item.Status == model.FreshnessLive && usual.Learned {
		// 别的服务还在打日志：按服务看，超过 15 分钟、也超过它自己平时最长的空档没来的，算这个服务的日志可能断了
		for _, sv := range usual.Services {
			quiet := now.Sub(sv.LastAt)
			if sv.Learned && quiet > eventStaleAfter && quiet > sv.MaxGap {
				item.SilentServices = append(item.SilentServices, model.SilentLogService{
					Service: sv.Service, LastDataAt: sv.LastAt.UTC().Format(time.RFC3339), UsualGapSeconds: int64(sv.MaxGap / time.Second)})
			}
		}
	}
	return item
}

// buildFreshnessItem 判定单个信号。
//
// collectorHealthy 决定超时后的措辞：采集链路正常时超时是 idle（没人访问），
// 链路本身有问题时是 stale（该救火了）。数据时刻比 now 还晚超过 clockSkewTolerance 时是 clock_skew（来源时钟异常，不算新鲜）
func buildFreshnessItem(signal string, at, now time.Time, staleAfter time.Duration, collectorHealthy bool) model.SignalFreshnessItem {
	if at.IsZero() {
		return model.SignalFreshnessItem{Signal: signal, Status: model.FreshnessAbsent}
	}

	lag := now.Sub(at)
	item := model.SignalFreshnessItem{
		Signal:     signal,
		LastDataAt: at.UTC().Format(time.RFC3339),
		LagSeconds: int64(lag.Seconds()),
		Status:     model.FreshnessLive,
	}
	if -lag > clockSkewTolerance {
		item.Status = model.FreshnessClockSkew
		return item
	}
	if lag <= staleAfter {
		return item
	}
	if collectorHealthy {
		item.Status = model.FreshnessIdle
	} else {
		item.Status = model.FreshnessStale
	}
	return item
}
