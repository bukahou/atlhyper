package machines

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/machines/scripts"
)

// spansKept 看最近几次没有声音的
const spansKept = 50

// silenceCache 各台机器最近几次没有声音是从什么时候到什么时候：判脚本每分钟都要，变了才再读库
type silenceCache struct {
	mu   sync.Mutex
	last map[string][]scripts.Span
}

func (c *silenceCache) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.last, id)
}

// BootedAt 这台机器最近一次开机（containers.Machines）；不知道时为零
func (s *Service) BootedAt(id string) time.Time {
	if m, ok := s.registry.get(id); ok {
		if r := s.LastReading(m); r != nil && r.Uptime > 0 {
			return r.Timestamp.Add(-time.Duration(r.Uptime) * time.Second)
		}
	}
	return time.Time{}
}

// OffSpans 这台机器没有声音的那几段（已经回来了的），与最近一次开机（scripts.Offline）。读不出来的当成没有，下一次再读
func (s *Service) OffSpans(ctx context.Context, id string) (off []scripts.Span, bootedAt time.Time) {
	bootedAt = s.BootedAt(id)
	s.silences.mu.Lock()
	defer s.silences.mu.Unlock()
	if known, ok := s.silences.last[id]; ok {
		return known, bootedAt
	}
	list, err := s.registry.repo.ListSilences(ctx, id, spansKept)
	if err != nil {
		log.Warn("读不出机器什么时候没有声音过", "machine", id, "err", err)
		return nil, bootedAt
	}
	off = []scripts.Span{}
	for _, one := range list {
		if one.EndedAt != nil {
			off = append(off, scripts.Span{From: one.StartedAt, To: *one.EndedAt})
		}
	}
	if s.silences.last == nil {
		s.silences.last = map[string][]scripts.Span{}
	}
	s.silences.last[id] = off
	return off, bootedAt
}
