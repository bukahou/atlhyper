package infra

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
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
	_, out.LostLastAt = intakeSpan(out.Lost)
	out.RefusedFrom, out.RefusedTo = intakeSpan(out.Refused)
	return out
}

// intakeSpan 几种信号合起来从什么时候到什么时候；一种都没有时都是 nil。时刻都是同一种写法（UTC，到秒），按字比就是按先后比
func intakeSpan(list []model.IntakeLoss) (from, to *string) {
	for _, l := range list {
		if from == nil || l.FirstAt < *from {
			from = &l.FirstAt
		}
		if to == nil || l.LastAt > *to {
			to = &l.LastAt
		}
	}
	return from, to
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
	for _, at := range []*string{in.LostLastAt, in.RefusedFrom, in.RefusedTo} {
		if at != nil {
			*at = moved(*at)
		}
	}
}
