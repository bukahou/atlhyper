// Package updatestest 测试用的 database.MachineUpdateRepository：放在内存里
package updatestest

import (
	"context"
	"sync"

	"AtlHyper/atlhyper_master/store/database"
)

// Memory 零值可用；Fail 不为 nil 时写都失败
type Memory struct {
	mu   sync.Mutex
	rows map[string]database.MachineUpdate
	auto map[string]bool
	Fail error
}

func (m *Memory) ListLive(context.Context) ([]*database.MachineUpdate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*database.MachineUpdate{}
	for _, row := range m.rows {
		out = append(out, &row)
	}
	return out, nil
}

func (m *Memory) Save(_ context.Context, rows []*database.MachineUpdate, remove []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail != nil {
		return m.Fail
	}
	if m.rows == nil {
		m.rows = map[string]database.MachineUpdate{}
	}
	for _, id := range remove {
		delete(m.rows, id)
	}
	for _, row := range rows {
		m.rows[row.MachineID] = *row
	}
	return nil
}

func (m *Memory) ListAuto(context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for id := range m.auto {
		out = append(out, id)
	}
	return out, nil
}

func (m *Memory) SetAuto(_ context.Context, clusterID string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail != nil {
		return m.Fail
	}
	if m.auto == nil {
		m.auto = map[string]bool{}
	}
	if delete(m.auto, clusterID); on {
		m.auto[clusterID] = true
	}
	return nil
}

var _ database.MachineUpdateRepository = (*Memory)(nil)
