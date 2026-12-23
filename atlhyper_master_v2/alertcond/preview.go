package alertcond

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"

	"golang.org/x/sync/errgroup"
)

// 节点最多回放几个（「所有节点」时每个节点一条指令），同时查几个；整次回放最多等多久（要短于网关写超时 60 秒）
const (
	maxPreviewNodes = 20
	previewParallel = 5
	previewTimeout  = 45 * time.Second
)

// CommandRunner 下发查询指令并等结果（operations.CommandService 满足）
type CommandRunner interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

// SetHistory 接上回放用的历史查询（经 Agent 查 ClickHouse）；没接上时回放返回不支持
func (s *Service) SetHistory(cmds CommandRunner, timeout time.Duration) {
	s.cmds, s.cmdTimeout = cmds, timeout
}

// sample 某个时刻（一个桶）的值
type sample struct {
	at    time.Time
	value float64
	dirty bool // 这一格有过一次不正常（探测：有失败，没到门槛也算）
}

// Preview 照这条条件回放过去 7 天：用历史（按桶的平均）逐格判；过没过线、持续多久、复发与实时同一套函数（只是粒度粗）
func (s *Service) Preview(ctx context.Context, in model.ConditionInput) (*model.ConditionPreview, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	out := &model.ConditionPreview{Fires: []model.ConditionFire{}, DaysBack: model.PreviewDays}
	switch {
	case in.Target.Kind == model.ConditionTargetPod:
		out.UnsupportedReason = model.PreviewNoPodHistory
		return out, nil
	case in.Metric == "probe.cert_days_left":
		out.UnsupportedReason = model.PreviewNoCertHistory
		return out, nil
	case in.Target.Kind == model.ConditionTargetHost && s.probes == nil,
		in.Target.Kind == model.ConditionTargetErrorGroup && s.errors == nil,
		(in.Target.Kind == model.ConditionTargetService || in.Target.Kind == model.ConditionTargetNode || in.Target.Kind == model.ConditionTargetPVC) && s.cmds == nil:
		return out, nil // 没接上历史来源
	}
	ctx, cancel := context.WithTimeout(ctx, previewTimeout)
	defer cancel()
	series, err := s.history(ctx, in)
	if err != nil {
		return nil, err
	}
	out.Supported = true
	out.DataFrom = previewDataFrom(series, s.now())
	steps, fires := replay(series, in.Metric, in.Op, *in.Threshold, *in.ForSeconds)
	out.EvaluatedPoints, out.StepSeconds, out.FireCount = steps.points, steps.seconds, len(fires)
	if len(fires) > model.MaxPreviewFires {
		fires = fires[len(fires)-model.MaxPreviewFires:] // 留最近的
	}
	out.Fires = append(out.Fires, fires...)
	return out, nil
}

// history 条件对象过去 7 天的值（每个对象一串，按时间排好）
func (s *Service) history(ctx context.Context, in model.ConditionInput) ([][]sample, error) {
	since := fmt.Sprintf("%dh", model.PreviewDays*24)
	switch in.Target.Kind {
	case model.ConditionTargetService:
		// 带命名空间：与实时判断（readings 按命名空间 + 名字找服务）同一个对象，同名服务在别的命名空间不混进来
		p := command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: in.Target.Name, Namespace: in.Target.Namespace, Env: in.Target.Env, TimeWindow: command.TimeWindow{Since: since}}
		var res struct {
			Points []apm.TimePoint `json:"points"`
		}
		if err := s.query(ctx, in.ClusterID, command.ActionQueryTraces, p.ToParams(), p.Validate(), &res); err != nil {
			return nil, err
		}
		var one []sample
		for _, pt := range res.Points {
			v, ok := serviceValue(pt, in.Metric)
			if ok {
				one = append(one, sample{at: pt.Timestamp, value: v})
			}
		}
		return [][]sample{one}, nil
	case model.ConditionTargetHost:
		series, err := s.probes.ProbeSeriesSince(ctx, in.ClusterID, in.Target.Name, model.PreviewDays*24*time.Hour, previewProbeBucket)
		if err != nil {
			return nil, fmt.Errorf("查探测历史: %w", err)
		}
		return [][]sample{consecutiveFailures(series)}, nil
	case model.ConditionTargetErrorGroup:
		return s.errorHistory(ctx, in)
	case model.ConditionTargetPVC:
		p := command.QueryMetricsParams{SubAction: command.MetricsVolumeSeries, Namespace: in.Target.Namespace, PVC: in.Target.Name,
			Since: since, StepSeconds: int(previewVolumeStep / time.Second)}
		var res []metrics.VolumeSeries
		if err := s.query(ctx, in.ClusterID, command.ActionQueryMetrics, p.ToParams(), p.Validate(), &res); err != nil {
			return nil, err
		}
		out := make([][]sample, 0, len(res))
		for _, v := range res {
			var one []sample
			for _, pt := range v.Points {
				if pt.CapacityBytes > 0 {
					one = append(one, sample{at: pt.At, value: float64(pt.UsedBytes) / float64(pt.CapacityBytes) * 100})
				}
			}
			out = append(out, one)
		}
		return out, nil
	case model.ConditionTargetNode:
		nodes := s.nodesOf(in)
		out := make([][]sample, len(nodes))
		g, gctx := errgroup.WithContext(ctx)
		g.SetLimit(previewParallel) // 「所有节点」：有上限地并发，原来逐个串行，节点多时超过网关时限
		for i, node := range nodes {
			g.Go(func() error {
				pts, err := s.nodeHistory(gctx, in.ClusterID, node, in.Metric, since)
				if err != nil {
					return err
				}
				var one []sample
				for _, pt := range pts {
					one = append(one, sample{at: pt.Timestamp, value: pt.Value})
				}
				out[i] = one
				return nil
			})
		}
		if err := g.Wait(); err != nil {
			return nil, err
		}
		return out, nil
	}
	return nil, nil
}

// previewVolumeStep 存储卷回放每格多长（用量变得慢；7 天 336 格，命名空间里所有 PVC 时最多 20 个）
const previewVolumeStep = 30 * time.Minute

// previewProbeBucket 探测回放每格多长（7 天 336 格，在探测一次能取的格数以内）
const previewProbeBucket = 30 * time.Minute

// consecutiveFailures 按格算到这一格末尾为止的连续失败次数：整格都失败就接着累加，有一次成功就清零
// （格里成功与失败的先后不知道，宁可少算）；这一格没有探测时不出点
func consecutiveFailures(series *model.ProbeSeries) []sample {
	if series == nil {
		return nil
	}
	points := append([]model.ProbeSeriesPoint(nil), series.Points...)
	sort.Slice(points, func(i, j int) bool { return points[i].At < points[j].At }) // RFC 3339（UTC）按字面即按时间
	var out []sample
	var run int64
	for _, p := range points {
		at, err := time.Parse(time.RFC3339, p.At)
		if err != nil || p.Count == 0 {
			continue
		}
		if p.Failed >= p.Count {
			run += p.Count
		} else {
			run = 0
		}
		out = append(out, sample{at: at, value: float64(run), dirty: p.Failed > 0})
	}
	return out
}

// previewErrorStep 错误回放每格多长（7 天 2016 格；最短的时间段 5 分钟正好一格）
const previewErrorStep = 5 * time.Minute

// errorHistory 一种错误过去 7 天按 5 分钟一格的次数，每个点数「到这一格末尾为止的那一段」（滚动相加，与实时按「已刷新到」往回数同一个意思）；
// 7 天里没有这一种时没有点（一次都不触发）
func (s *Service) errorHistory(ctx context.Context, in model.ConditionInput) ([][]sample, error) {
	spec, _ := model.ConditionMetricOf(in.Metric) // Validate 已确认在允许名单里
	to := s.now().UTC().Truncate(previewErrorStep)
	series, err := s.errors.ErrorCountSeries(ctx, in.ClusterID, in.Target.Name, to.Add(-model.PreviewDays*24*time.Hour), to, previewErrorStep)
	if errors.Is(err, model.ErrErrorGroupNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查错误历史: %w", err)
	}
	return [][]sample{rollingCounts(series, spec.WindowSeconds)}, nil
}

// rollingCounts 第 i 个点 = 第 i 格往前共 window 长的各格次数之和，时刻记在第 i 格的末尾
func rollingCounts(series *model.ErrorCountSeries, windowSeconds int) []sample {
	if series == nil || series.StepSeconds <= 0 {
		return nil
	}
	step := time.Duration(series.StepSeconds) * time.Second
	span := max(1, windowSeconds/series.StepSeconds)
	out := make([]sample, 0, len(series.Buckets))
	var sum int64
	for i, n := range series.Buckets {
		sum += n
		if i >= span {
			sum -= series.Buckets[i-span]
		}
		out = append(out, sample{at: series.From.Add(time.Duration(i+1) * step), value: float64(sum)})
	}
	return out
}

// nodeHistoryKey 条件指标 → 节点历史里的键（磁盘不在这里：见 nodeHistory）
var nodeHistoryKey = map[string]string{"node.cpu": "cpu", "node.memory": "memory", "node.temperature": "temp"}

// nodeHistory 一个节点这项指标的历史。磁盘的实时读数是最满的已挂载分区，节点历史里的 disk 是根分区，
// 回放另取「每格最满的分区」那条，与实时同一个口径
func (s *Service) nodeHistory(ctx context.Context, clusterID, node, metric, since string) ([]metrics.Point, error) {
	if metric == "node.disk" {
		p := command.QueryMetricsParams{SubAction: command.MetricsNodeDiskFullest, NodeName: node, Since: since}
		var pts []metrics.Point
		err := s.query(ctx, clusterID, command.ActionQueryMetrics, p.ToParams(), p.Validate(), &pts)
		return pts, err
	}
	p := command.QueryMetricsParams{SubAction: command.MetricsGetHistory, NodeName: node, Since: since}
	var res map[string][]metrics.Point
	if err := s.query(ctx, clusterID, command.ActionQueryMetrics, p.ToParams(), p.Validate(), &res); err != nil {
		return nil, err
	}
	return res[nodeHistoryKey[metric]], nil
}

// serviceValue 回放：服务曲线上一个点的读数（门槛与实时同一个 serviceMetric）
func serviceValue(pt apm.TimePoint, metric string) (float64, bool) {
	return serviceMetric(metric, pt.RPS, pt.SuccessRate, pt.P95Ms)
}

// nodesOf 要回放的节点：给了名字就是它，否则是快照里的全部节点（最多 20 个）
func (s *Service) nodesOf(in model.ConditionInput) []string {
	if in.Target.Name != "" {
		return []string{in.Target.Name}
	}
	snap, err := s.snaps.GetSnapshot(in.ClusterID)
	if err != nil || snap == nil {
		return nil
	}
	var names []string
	for i := range snap.Nodes {
		if len(names) == maxPreviewNodes {
			break
		}
		names = append(names, snap.Nodes[i].GetName())
	}
	return names
}

func (s *Service) query(ctx context.Context, clusterID, action string, params map[string]any, invalid error, out any) error {
	if invalid != nil {
		return fmt.Errorf("%w：%v", model.ErrConditionInvalid, invalid)
	}
	res, err := s.cmds.ExecuteCommandSync(ctx, &model.CreateCommandRequest{ClusterID: clusterID, Action: action, Source: command.SourceWeb, Params: params}, s.cmdTimeout)
	if err != nil {
		return fmt.Errorf("查历史: %w", err)
	}
	if !res.Success {
		return fmt.Errorf("查历史失败: %s", res.Error)
	}
	if err := json.Unmarshal([]byte(res.Output), out); err != nil {
		return fmt.Errorf("解析历史: %w", err)
	}
	return nil
}

type stepInfo struct{ points, seconds int }

// replay 把各对象的历史按时间对齐（同一格里任一对象过线就算过线，有一个对象有读数就算有读数），
// 逐格交给与实时同一个 tick 判持续与复发：开事件（含恢复后稳定够久另开的一起）与复发各算一次触发。
// 一格的平均过线算整格都过线；相邻两格之间缺了的格算没有读数（与实时没有读数一样：计时断开，不算回到线内）
func replay(series [][]sample, metric, op string, threshold float64, forSeconds int) (stepInfo, []model.ConditionFire) {
	info, run := replayRun(series, metric, op, threshold, forSeconds)
	fires := make([]model.ConditionFire, len(run))
	for i, f := range run {
		fires[i] = f.ConditionFire
	}
	return info, fires
}

// replayFire 回放里的一次触发；newIncident = 开的是新的一起（没有事件时开，或恢复后稳定够久另开），否则是同一起复发
type replayFire struct {
	model.ConditionFire
	newIncident bool
}

// replayRun 回放的逐格推进（见 replay）
func replayRun(series [][]sample, metric, op string, threshold float64, forSeconds int) (stepInfo, []replayFire) {
	breachedAt := map[time.Time]bool{}
	dirtyAt := map[time.Time]bool{} // 这一格有过不正常（严格恢复的指标：事件进行中不算回到线内）
	for _, one := range series {
		for _, sm := range one {
			if sm.dirty {
				dirtyAt[sm.at] = true
			}
			if model.ConditionBreached(op, sm.value, threshold) {
				breachedAt[sm.at] = true
			} else if _, ok := breachedAt[sm.at]; !ok {
				breachedAt[sm.at] = false
			}
		}
	}
	times := make([]time.Time, 0, len(breachedAt))
	for at := range breachedAt {
		times = append(times, at)
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	step := 0
	if len(times) > 1 {
		step = int(times[1].Sub(times[0]).Seconds())
		for i := 2; i < len(times); i++ {
			step = min(step, int(times[i].Sub(times[i-1]).Seconds()))
		}
	}
	width := time.Duration(max(step, 1)) * time.Second
	hold := time.Duration(forSeconds) * time.Second
	exitHold, strict := recoveryOf(metric, op)

	var fires []replayFire
	st := &condState{}
	open := -1 // 还在累计持续时长的那次触发
	for i, at := range times {
		if i > 0 && at.Sub(times[i-1]) > width {
			gapAt := times[i-1].Add(width)
			if _, drop := st.tick(gapAt, gapAt, false, false, hold, exitRule{hold: exitHold}); drop {
				st = &condState{}
			}
			open = -1
		}
		breached := breachedAt[at]
		adv, drop := st.tick(at.Add(width), at, true, breached, hold, exitRule{hold: exitHold, dirty: strict && dirtyAt[at]})
		switch adv {
		case advHeld, advReopen:
			st.fire()
			fires = append(fires, replayFire{ConditionFire: model.ConditionFire{At: st.breachSince.UTC().Format(time.RFC3339)}, newIncident: true})
			open = len(fires) - 1
		case advRecur:
			fires = append(fires, replayFire{ConditionFire: model.ConditionFire{At: st.breachSince.UTC().Format(time.RFC3339)}})
			open = len(fires) - 1
		}
		if open >= 0 {
			if breached {
				fires[open].DurationSeconds = int(at.Add(width).Sub(st.breachSince).Seconds())
			} else {
				open = -1
			}
		}
		if drop {
			st = &condState{}
		}
	}
	return stepInfo{points: len(times), seconds: step}, fires
}

// previewFullSlack 最早的数据比窗口开头晚这么多以内，算有整段历史：保留期的边界不齐，请求少的服务开头也会空几个小时
const previewFullSlack = 24 * time.Hour

// previewDataFrom 历史没有 PreviewDays 天那么长时，最早的数据是什么时候；够长、或一个点都没有时为 nil
func previewDataFrom(series [][]sample, now time.Time) *string {
	var earliest time.Time
	for _, one := range series {
		for _, sm := range one {
			if earliest.IsZero() || sm.at.Before(earliest) {
				earliest = sm.at
			}
		}
	}
	return model.WatchedWithin(earliest, now.Add(previewFullSlack-model.PreviewDays*24*time.Hour))
}
