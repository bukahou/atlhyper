package machines

import (
	"context"
	"encoding/json"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

// readCollect 从库里读回收什么、那台机器上装的是哪一份
func (m *Machine) readCollect(row *database.Machine) error {
	if err := json.Unmarshal([]byte(row.Collect), &m.Collect); err != nil {
		return fmt.Errorf("机器 %s 收什么读不懂: %w", row.Name, err)
	}
	if row.Installed == "" {
		return nil
	}
	m.Installed = &Installed{}
	if err := json.Unmarshal([]byte(row.Installed), m.Installed); err != nil {
		return fmt.Errorf("机器 %s 装的是什么读不懂: %w", row.Name, err)
	}
	return nil
}

// setCollect 改收什么；机器上什么时候照新的来见 Service.SetCollect
func (r *registry) setCollect(ctx context.Context, id string, collect Collect) (Machine, error) {
	collect, wrong, err := collect.normalize()
	if err != nil {
		return Machine{}, &CollectError{Path: wrong, Err: err}
	}
	kept, err := json.Marshal(collect)
	if err != nil {
		return Machine{}, err
	}
	if err := r.repo.SetCollect(ctx, id, string(kept)); err != nil {
		return Machine{}, err
	}
	return r.change(id, func(m *Machine) { m.Collect = collect })
}

func (r *registry) setInstalled(ctx context.Context, id string, installed Installed) error {
	kept, err := json.Marshal(installed)
	if err != nil {
		return err
	}
	if err := r.repo.SetInstalled(ctx, id, string(kept)); err != nil {
		return err
	}
	_, err = r.change(id, func(m *Machine) { m.Installed = &installed })
	return err
}
