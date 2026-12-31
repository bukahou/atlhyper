// retention.go 存着的统计各留多久、怎么删（主控每小时清理一次）。

package hourstats

import (
	"context"
	"maps"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
)

// spareDay 比看得到的多留一天：时间范围的起点落在那一天中间时也有数
const spareDay = 24 * time.Hour

// Retention 一类存着的统计留多久、怎么删掉更早的
type Retention struct {
	Name  string
	Keep  time.Duration
	Purge func(ctx context.Context, before time.Time) (int64, error)
}

// Retentions 存着的几类统计各留多久
func (s *Service) Retentions() []Retention {
	return []Retention{
		{"按小时的统计（接口、调用、日志）", maxWindow + spareDay, s.purgeHours([]string{apm.HourPartOperations, apm.HourPartCalls, partLogs})},
		{"按小时的统计（服务、机器、网址）", history.KeepHours + spareDay, s.purgeHours(longParts)},
		{"按天的统计", history.KeepDays + spareDay, s.purgeDays},
	}
}

// purgeHours 删掉这几份里早于 before 的小时
func (s *Service) purgeHours(parts []string) func(ctx context.Context, before time.Time) (int64, error) {
	return func(ctx context.Context, before time.Time) (int64, error) {
		n, err := s.repo.DeleteBefore(ctx, parts, before)
		if err != nil {
			return 0, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, held := range s.index {
			for _, part := range parts {
				maps.DeleteFunc(held[part], func(hour int64, _ stored) bool { return hour < before.Unix() })
			}
		}
		return n, nil
	}
}

// purgeDays 删掉早于 before 的天
func (s *Service) purgeDays(ctx context.Context, before time.Time) (int64, error) {
	n, err := s.days.DeleteBefore(ctx, before)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.dayIndex, func(k storedDay, _ stored) bool { return k.day < before.Unix() })
	return n, nil
}
