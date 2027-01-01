package query

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

const (
	// queueFillingPct 等着写进库的排到这个比例：写库跟不上
	queueFillingPct = 50
	// queueStaleAfter 队列的读数旧到这个程度就说不出现在排了多长（一分钟一个读数）
	queueStaleAfter = 10 * time.Minute
	// intakeRecent 多久以内的算最近
	intakeRecent = time.Hour
)

// intakeSignals 几种信号的先后
var intakeSignals = []string{cluster.IntakeTraces, cluster.IntakeLogs, cluster.IntakeMetrics}

// intakeOf 快照里采集器报的收与写的情况，按 now 判；没有（旧版 Station、采集器没有抓自己）时为 nil
func intakeOf(otel *cluster.OTelSnapshot, now time.Time) *model.TelemetryIntake {
	if otel == nil || otel.Intake == nil {
		return nil
	}
	in := otel.Intake
	out := &model.TelemetryIntake{}
	if !in.QueueAt.IsZero() && now.Sub(in.QueueAt) <= queueStaleAfter {
		pct := in.QueuePct
		out.QueuePct, out.QueueFilling = &pct, pct >= queueFillingPct
	}
	views := func(losses []cluster.IntakeLoss) []model.IntakeLoss {
		list := []model.IntakeLoss{}
		for _, signal := range intakeSignals {
			i := slices.IndexFunc(losses, func(l cluster.IntakeLoss) bool { return l.Signal == signal })
			if i < 0 {
				continue
			}
			l := losses[i]
			out.Recent = out.Recent || now.Sub(l.LastAt) <= intakeRecent
			list = append(list, model.IntakeLoss{Signal: signal, Items: l.Items, FirstAt: l.FirstAt.UTC().Format(time.RFC3339), LastAt: l.LastAt.UTC().Format(time.RFC3339)})
		}
		return list
	}
	out.Lost, out.Refused = views(in.Lost), views(in.Refused)
	return out
}

// shiftIntake 各时刻换成主控的钟
func shiftIntake(in *model.TelemetryIntake, moved func(string) string) {
	if in == nil {
		return
	}
	for _, list := range [][]model.IntakeLoss{in.Lost, in.Refused} {
		for i := range list {
			list[i].FirstAt, list[i].LastAt = moved(list[i].FirstAt), moved(list[i].LastAt)
		}
	}
}
