// fill_hours.go 后台做的一条条：按个数核对存着的小时，备几个小时，拆成一份、一个整点一行存下。

package hourstats

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// next 接下来备哪几个相连的小时：从最近的往前。上次核对之后又定下来的小时也算要备的
func (k *check) next(settled time.Time, limit int) []int64 {
	for h := k.until; h.Before(settled); h = h.Add(time.Hour) {
		k.need[h.Unix()] = true
	}
	if settled.After(k.until) {
		k.until = settled
	}
	if len(k.need) == 0 {
		return nil
	}
	newest := int64(0)
	for h := range k.need {
		newest = max(newest, h)
	}
	hours := []int64{newest}
	for len(hours) < limit && k.need[hours[len(hours)-1]-3600] {
		hours = append(hours, hours[len(hours)-1]-3600)
	}
	slices.Sort(hours)
	return hours
}

// ask 问 Agent 要按小时的统计（没有人在等）
func (s *Service) ask(ctx context.Context, clusterID string, sig signal, parts []string, r command.HourRange) (hourPayload, error) {
	p := hourParams(sig.action, parts, []command.HourRange{r}, true)
	if err := p.Validate(); err != nil {
		return hourPayload{}, err
	}
	res, err := s.cmds.ExecuteCommandSync(ctx, &model.CreateCommandRequest{ClusterID: clusterID, Action: sig.action, Params: p.ToParams(), Source: command.SourceWeb}, fillTimeout)
	if err != nil {
		return hourPayload{}, err
	}
	if !res.Success {
		return hourPayload{}, &agentRefused{res.Code}
	}
	return decodeAnswer(sig.action, []byte(res.Output))
}

// agentRefused Agent 执行了但失败（只带类别）
type agentRefused struct{ code string }

func (e *agentRefused) Error() string { return "Station 查询失败: " + e.code }

// check 数一遍 ClickHouse 里每个整点有多少行，与存着的比：对不上的、没存的记为要备；没有数据的直接记成空的
func (s *Service) check(ctx context.Context, clusterID string, sig signal, c *clusterFill, now, settled time.Time) error {
	from := settled.Add(-maxWindow)
	p, err := s.ask(ctx, clusterID, sig, []string{sig.counts}, command.HourRange{From: from, To: settled})
	var refused *agentRefused
	if errors.As(err, &refused) && (refused.code == command.CodeInvalidParams || refused.code == command.CodeNotConfigured) {
		s.markUnsupported(clusterID)
		return nil
	}
	if err != nil {
		return err
	}
	counts := countsOf(p)
	done := &check{at: now, until: settled, need: map[int64]bool{}, skip: map[int64]bool{}}
	if before := c.checked[sig.action]; before != nil {
		done.skip, done.ready = before.skip, before.ready
	}
	var empty []database.HourStatsRow
	for h := from; h.Before(settled); h = h.Add(time.Hour) {
		n := counts[h.Unix()]
		for _, part := range sig.parts {
			if st, ok := s.lookup(clusterID, part, h.Unix()); ok && st.sourceRows == n {
				continue
			}
			if n > 0 {
				if !done.skip[h.Unix()] {
					done.need[h.Unix()] = true
				}
				continue
			}
			empty = append(empty, rowOf(clusterID, part, h.Unix(), 0, nil, now))
		}
	}
	if len(empty) > 0 {
		if err := s.save(ctx, empty); err != nil {
			return err
		}
	}
	c.checked[sig.action] = done
	if len(done.need) > 0 {
		log.Info("按小时的统计有要备的", "cluster", clusterID, "query", sig.action, "hours", len(done.need))
	}
	return nil
}

// fillHours 备几个相连的小时，几份一起存
func (s *Service) fillHours(ctx context.Context, clusterID string, sig signal, c *clusterFill, done *check, hours []int64) error {
	r := command.HourRange{From: time.Unix(hours[0], 0).UTC(), To: time.Unix(hours[len(hours)-1]+3600, 0).UTC()}
	p, err := s.ask(ctx, clusterID, sig, append([]string{sig.counts}, sig.parts...), r)
	if errors.Is(err, errTruncated) {
		if len(hours) > 1 {
			c.single = true
			return nil
		}
		log.Warn("一个小时里的组太多，按小时的统计存不下，包含它的长时间范围照旧整段现查", "cluster", clusterID, "query", sig.action, "hour", r.From)
		done.skip[hours[0]] = true
		delete(done.need, hours[0])
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := rowsOf(clusterID, sig, hours, p, s.now())
	if err != nil {
		return fmt.Errorf("压缩按小时的统计: %w", err)
	}
	if err := s.save(ctx, rows); err != nil {
		return err
	}
	for _, h := range hours {
		delete(done.need, h)
	}
	return nil
}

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
			split[part][hour] = &hourPayload{}
			if part == partLogs {
				split[part][hour].Logs = &logmodel.HourStats{Scheme: logmodel.HourStatsScheme}
			} else {
				split[part][hour].Traces = &apm.HourStats{Scheme: apm.HourStatsScheme}
			}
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
	rows := make([]database.HourStatsRow, 0, len(hours)*len(sig.parts))
	for _, hour := range hours {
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
