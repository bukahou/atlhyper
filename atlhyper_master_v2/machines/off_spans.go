package machines

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/machines/scripts"
	"AtlHyper/model_v3/machine"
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

// OffSpans 这台机器没有声音的那几段（已经回来了的），与最近一次开机（scripts.Offline）。读不出来的当成没有，下一次再读
func (s *Service) OffSpans(ctx context.Context, id string) (off []scripts.Span, bootedAt time.Time) {
	if m, ok := s.registry.get(id); ok {
		if r := s.LastReading(m); r != nil && r.Uptime > 0 {
			bootedAt = r.Timestamp.Add(-time.Duration(r.Uptime) * time.Second)
		}
	}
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

// noteScripts 记下快照里的脚本；没有登记的、吊销了的机器的不记
func (s *Service) noteScripts(clusterID string, list []machine.Script) {
	if len(list) == 0 {
		return
	}
	byName := map[string][]machine.Script{}
	for _, one := range list {
		byName[one.Machine] = append(byName[one.Machine], one)
	}
	for _, m := range s.registry.list(clusterID) {
		s.scripts.Note(context.Background(), m.ID, byName[m.Name])
	}
}

// Scripts 一台机器上的脚本
func (s *Service) Scripts(ctx context.Context, m Machine) []scripts.Script {
	return s.scripts.Of(ctx, m.ID)
}

// SetItemQuiet 机器上的一样东西不提醒，或重新提醒。没有这台机器返回 database.ErrMachineNotFound，没有这一样返回 ErrMachineItemNotFound
func (s *Service) SetItemQuiet(ctx context.Context, id string, item database.MachineItemRef, quiet bool) (Machine, error) {
	m, ok := s.registry.get(id)
	if !ok {
		return Machine{}, database.ErrMachineNotFound
	}
	item.MachineID = id
	return m, s.scripts.SetQuiet(ctx, item, quiet)
}
