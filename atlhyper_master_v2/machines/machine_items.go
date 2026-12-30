package machines

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/machines/containers"
	"AtlHyper/atlhyper_master_v2/machines/scripts"
	"AtlHyper/model_v3/machine"
)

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
	if item.Kind == containers.Kind {
		return m, s.containers.SetQuiet(ctx, item, quiet)
	}
	return m, s.scripts.SetQuiet(ctx, item, quiet)
}

// noteContainers 记下快照里的容器
func (s *Service) noteContainers(clusterID string, list []machine.Containers) {
	if len(list) == 0 {
		return
	}
	byName := map[string]*machine.Containers{}
	for i := range list {
		byName[list[i].Machine] = &list[i]
	}
	for _, m := range s.registry.list(clusterID) {
		s.containers.Note(m.ID, byName[m.Name])
	}
}

// Containers 一台机器上的容器；at 是最近一次看是什么时候，太久没看到的 fresh 为假
func (s *Service) Containers(m Machine) (list []containers.Container, at time.Time, fresh bool) {
	return s.containers.Of(m.ID)
}

// logDrops 各台机器最近一小时超过上限、没有收的日志：Station 随快照送来，只在内存里
type logDrops struct {
	mu   sync.RWMutex
	last map[string][]machine.LogDrop // 按集群
}

func (s *Service) noteLogDrops(clusterID string, list []machine.LogDrop) {
	s.drops.mu.Lock()
	defer s.drops.mu.Unlock()
	if s.drops.last == nil {
		s.drops.last = map[string][]machine.LogDrop{}
	}
	s.drops.last[clusterID] = list
}

// LogDrop 这台机器最近一小时没有收的日志；没有的为 nil
func (s *Service) LogDrop(m Machine) *machine.LogDrop {
	s.drops.mu.RLock()
	defer s.drops.mu.RUnlock()
	for _, one := range s.drops.last[m.ClusterID] {
		if one.Machine == m.Name {
			return &one
		}
	}
	return nil
}
