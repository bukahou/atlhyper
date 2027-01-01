// Package itemstest 测试用的 database.MachineItemRepository：放在内存里
package itemstest

import (
	"context"
	"maps"
	"slices"
	"sync"

	"AtlHyper/atlhyper_master/store/database"
)

// Memory 零值可用；Fail 不为 nil 时写都失败
type Memory struct {
	mu   sync.Mutex
	rows map[database.MachineItemRef]database.MachineItem
	Fail error
}

func (m *Memory) ListLive(_ context.Context, kinds ...string) ([]*database.MachineItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*database.MachineItem{}
	for row := range maps.Values(m.rows) {
		if slices.Contains(kinds, row.Kind) {
			out = append(out, &row)
		}
	}
	return out, nil
}

func (m *Memory) Save(_ context.Context, items []*database.MachineItem) error {
	return m.write(func() {
		for _, item := range items {
			row := *item
			row.Quiet = m.rows[item.MachineItemRef].Quiet
			m.rows[item.MachineItemRef] = row
		}
	})
}

func (m *Memory) SetQuiet(_ context.Context, ref database.MachineItemRef, quiet bool) error {
	found := false
	err := m.write(func() {
		if row, ok := m.rows[ref]; ok {
			found, row.Quiet = true, quiet
			m.rows[ref] = row
		}
	})
	if err == nil && !found {
		err = database.ErrMachineItemNotFound
	}
	return err
}

func (m *Memory) Delete(_ context.Context, refs []database.MachineItemRef) error {
	return m.write(func() {
		for _, ref := range refs {
			delete(m.rows, ref)
		}
	})
}

func (m *Memory) write(change func()) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail != nil {
		return m.Fail
	}
	if m.rows == nil {
		m.rows = map[database.MachineItemRef]database.MachineItem{}
	}
	change()
	return nil
}

var _ database.MachineItemRepository = (*Memory)(nil)
