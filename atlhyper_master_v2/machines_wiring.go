package atlhyper_master_v2

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/store/database"
)

// newMachines 不在 K8s 里的机器：登记着的从库里读回，读不出来就启动失败
func newMachines(ctx context.Context, db *database.DB, store datahub.Store) (*machines.Service, error) {
	svc, err := machines.NewMachineService(ctx, db.Machine, db.MachineItem, db.MachineUpdate, machineClusters{registered: db.Cluster, store: store}, nil)
	if err != nil {
		return nil, fmt.Errorf("不在 K8s 里的机器: %w", err)
	}
	return svc, nil
}

// machineClusters 登记机器时要问的：有没有这个集群、它的节点叫什么
type machineClusters struct {
	registered database.ClusterRepository
	store      datahub.Store
}

func (c machineClusters) NodeNames(ctx context.Context, clusterID string) (names []string, known bool, err error) {
	row, err := c.registered.GetByID(ctx, clusterID)
	if err != nil {
		return nil, false, fmt.Errorf("读集群: %w", err)
	}
	snap, err := c.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, row != nil, nil // 没有快照（还没连上过、主控刚启动）：只核对不与别的机器重名
	}
	for i := range snap.Nodes {
		names = append(names, snap.Nodes[i].GetName())
	}
	return names, true, nil
}
