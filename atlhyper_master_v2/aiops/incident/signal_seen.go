package incident

import (
	"context"
	"fmt"
	"time"
)

// SignalSeen 一个主体的事件里有没有这种信号（指标 + 原因码），最近一次看到在 [from, to] 里
func (s *Store) SignalSeen(ctx context.Context, clusterID, subjectKey, metric, reason string, from, to time.Time) (bool, error) {
	incidents, err := s.repo.ListByEntity(ctx, clusterID, []string{subjectKey}, from)
	if err != nil {
		return false, fmt.Errorf("读主体 %s 近来的事件: %w", subjectKey, err)
	}
	for _, inc := range incidents {
		if inc.Subject != subjectKey {
			continue
		}
		signals, err := s.repo.GetSignals(ctx, inc.ID)
		if err != nil {
			return false, fmt.Errorf("读事件 %s 的信号: %w", inc.ID, err)
		}
		for _, r := range signals {
			if r.Metric == metric && r.Reason == reason && !r.LastSeen.Before(from) && !r.LastSeen.After(to) {
				return true, nil
			}
		}
	}
	return false, nil
}
