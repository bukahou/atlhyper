// fill_hours.go 后台做的一条条：按个数核对存着的小时，备几个小时存下。

package hourstats

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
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
		s.markUnsupported(clusterID, sig.group)
		return nil
	}
	if err != nil {
		return err
	}
	counts := countsOf(p)
	done := &check{at: now, until: settled, need: map[int64]bool{}, skip: map[int64]bool{}, stuck: map[int64]bool{}}
	if before := c.checked[sig.name]; before != nil {
		done.skip, done.ready = before.skip, before.ready
	}
	var empty []database.HourStatsRow
	first := firstHour(counts)
	for h := from; h.Before(settled); h = h.Add(time.Hour) {
		n := counts[h.Unix()]
		for _, part := range sig.parts {
			st, stored := s.lookup(clusterID, part, h.Unix())
			if stored && st.sourceRows == n || s.frozen(clusterID, part, h.Unix(), n) {
				continue
			}
			if sig.sparse && (n == 0 || h.Unix() == first && st.sourceRows == 0) {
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
	if err := s.save(ctx, empty); err != nil {
		return err
	}
	c.checked[sig.name] = done
	if len(done.need) > 0 {
		log.Info("按小时的统计有要备的", "cluster", clusterID, "what", sig.name, "hours", len(done.need))
	}
	return nil
}

// fillHours 备几个相连的小时，几份一起存
func (s *Service) fillHours(ctx context.Context, clusterID string, sig signal, c *clusterFill, done *check, hours []int64) error {
	r := command.HourRange{From: time.Unix(hours[0], 0).UTC(), To: time.Unix(hours[len(hours)-1]+3600, 0).UTC()}
	p, err := s.ask(ctx, clusterID, sig, append([]string{sig.counts}, sig.parts...), r)
	if errors.Is(err, errTruncated) {
		if len(hours) > 1 {
			c.single[sig.name] = true
			return nil
		}
		log.Warn("一个小时里的组太多，按小时的统计存不下，包含它的长时间范围照旧整段现查", "cluster", clusterID, "what", sig.name, "hour", r.From)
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
	if err := s.save(ctx, s.withoutFrozen(rows)); err != nil {
		return err
	}
	for _, h := range hours {
		delete(done.need, h)
	}
	return nil
}

// firstHour ClickHouse 里还有数据的最早那个整点：它可能已经过期了一半，数出来的个数看不出来
func firstHour(counts map[int64]int64) int64 {
	first := int64(math.MaxInt64)
	for h, n := range counts {
		if n > 0 {
			first = min(first, h)
		}
	}
	return first
}
