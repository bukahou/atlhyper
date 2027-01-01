// rows.go Station 给的几个小时拆成一份、一个整点一行。

package hourstats

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
	logmodel "AtlHyper/model_v3/log"
)

// countsOf 每个整点一共多少行
func countsOf(p hourPayload) map[int64]int64 {
	out := map[int64]int64{}
	if p.Traces != nil {
		for _, c := range p.Traces.Counts {
			out[c.Hour] = c.Count
		}
	}
	if p.Logs != nil {
		for _, c := range p.Logs.Counts {
			out[c.Hour] = c.Count
		}
	}
	if p.History != nil { // 机器与网址分开问，只会有一样
		for _, c := range slices.Concat(p.History.MachineCounts, p.History.SiteCounts) {
			out[c.Hour] = c.Count
		}
	}
	return out
}

func rowOf(clusterID, part string, hour, sourceRows int64, payload []byte, now time.Time) database.HourStatsRow {
	return database.HourStatsRow{Payload: payload, ComputedAt: now, HourStatsKey: database.HourStatsKey{
		ClusterID: clusterID, Part: part, Hour: time.Unix(hour, 0).UTC(), Scheme: schemeOf(part), SourceRows: sourceRows}}
}

// rowsOf 把几个小时的结果拆成一份、一个整点一行
func rowsOf(clusterID string, sig signal, hours []int64, p hourPayload, now time.Time) ([]database.HourStatsRow, error) {
	counts := countsOf(p)
	split := map[string]map[int64]*hourPayload{}
	at := func(part string, hour int64) *hourPayload {
		if split[part] == nil {
			split[part] = map[int64]*hourPayload{}
		}
		if split[part][hour] == nil {
			one := &hourPayload{}
			switch part {
			case partLogs:
				one.Logs = &logmodel.HourStats{Scheme: logmodel.HourStatsScheme}
			case history.PartMachines, history.PartSites:
				one.History = &history.HourStats{Scheme: history.Scheme}
			default:
				one.Traces = &apm.HourStats{Scheme: apm.HourStatsScheme}
			}
			split[part][hour] = one
		}
		return split[part][hour]
	}
	if t := p.Traces; t != nil {
		for _, r := range t.Services {
			h := at(apm.HourPartServices, r.Hour).Traces
			h.Services = append(h.Services, r)
		}
		for _, r := range t.Operations {
			h := at(apm.HourPartOperations, r.Hour).Traces
			h.Operations = append(h.Operations, r)
		}
		for _, r := range t.Edges {
			h := at(apm.HourPartCalls, r.Hour).Traces
			h.Edges = append(h.Edges, r)
		}
		for _, r := range t.Clients {
			h := at(apm.HourPartCalls, r.Hour).Traces
			h.Clients = append(h.Clients, r)
		}
	}
	if l := p.Logs; l != nil {
		for _, r := range l.Levels {
			h := at(partLogs, r.Hour).Logs
			h.Levels = append(h.Levels, r)
		}
	}
	if m := p.History; m != nil {
		for _, r := range m.Machines {
			h := at(history.PartMachines, r.Hour).History
			h.Machines = append(h.Machines, r)
		}
		for _, r := range m.Sites {
			h := at(history.PartSites, r.Hour).History
			h.Sites = append(h.Sites, r)
		}
	}
	rows := make([]database.HourStatsRow, 0, len(hours)*len(sig.parts))
	for _, hour := range hours {
		if sig.sparse && counts[hour] == 0 {
			continue
		}
		for _, part := range sig.parts {
			var payload []byte
			if one := split[part][hour]; one != nil {
				var err error
				if payload, err = pack(*one); err != nil {
					return nil, err
				}
			}
			rows = append(rows, rowOf(clusterID, part, hour, counts[hour], payload, now))
		}
	}
	return rows, nil
}
