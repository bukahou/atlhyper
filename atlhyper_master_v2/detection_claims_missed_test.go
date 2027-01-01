package atlhyper_master_v2

import (
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/whileblind"
	"AtlHyper/atlhyper_master/detect/probes"
	"AtlHyper/atlhyper_master/notify/notifier/source"
	"AtlHyper/model_v3/apm"
)

// 监控数据断着的那一段：回来之后回头看的那一条查询（各服务按格的曲线）

// missedInScene 留着各段请求的集群，照 NewMaster 接上「断着的时候坏过又好了的」
func missedInScene(probed probes.CommandRunner) source.MissedReader {
	if w, ok := probed.(*sceneWorld); ok && w.archive != nil {
		return whileblind.NewReader(w, w)
	}
	return nil
}

// series 各服务在 [from, to) 里按格的请求数、成功率、P95，与 Station 查的同一个格宽
func (w *sceneWorld) series(from, to time.Time, out any) error {
	step := apm.ListSeriesStep(int64(to.Sub(from).Seconds()))
	all := apm.ServicesTimeSeries{StepSeconds: step, Services: []apm.ServiceTimeSeries{}}
	for _, a := range w.apps {
		cells := map[time.Time]*trafficWindow{}
		one := apm.ServiceTimeSeries{StepSeconds: step}
		for _, slot := range w.archive[a.name] {
			at := slot.at.Add(-sceneSlot)
			if at.Before(from) || !at.Before(to) {
				continue
			}
			bucket := at.Truncate(time.Duration(step) * time.Second)
			c := cells[bucket]
			if c == nil {
				c = &trafficWindow{}
				cells[bucket] = c
				one.Points = append(one.Points, apm.TimePoint{Timestamp: bucket})
			}
			c.calls, c.errors, c.sumMs = c.calls+slot.s.calls, c.errors+slot.s.errors, c.sumMs+slot.s.sumMs
			for i, n := range slot.s.latency {
				c.latency[i] += n
			}
		}
		points := one.Points[:0]
		for _, p := range one.Points {
			if row, ok := cells[p.Timestamp].row(a); ok {
				one.Service, one.Namespace, one.Environment = row.Name, row.Namespace, row.Environment
				p.RPS, p.SuccessRate, p.P95Ms = float64(row.SpanCount)/apm.BucketSeconds(p.Timestamp, step, from, to), row.SuccessRate, row.P95Ms
				points = append(points, p)
			}
		}
		if one.Points = points; len(points) > 0 {
			all.Services = append(all.Services, one)
		}
	}
	raw, err := json.Marshal(all)
	*(out.(*json.RawMessage)) = raw
	return err
}
