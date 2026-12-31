package snapshot

import (
	"context"
	"sync"

	"AtlHyper/model_v3/cluster"
)

// queryMachines 不在 K8s 里的机器：指标、脚本、容器各查各的，一路没查到不影响别的
func (s *snapshotService) queryMachines(ctx context.Context, snapshot *cluster.OTelSnapshot, wg *sync.WaitGroup, mu *sync.Mutex, markFailed func(list string)) {
	src := s.machines
	if src.Metrics != nil {
		queryInto(ctx, wg, mu, markFailed, listMachines, src.Metrics.ListMachineMetrics, &snapshot.Machines)
	}
	if src.Scripts != nil {
		queryInto(ctx, wg, mu, markFailed, listMachineScripts, src.Scripts.ListMachineScripts, &snapshot.MachineScripts)
	}
	if src.Containers != nil {
		queryInto(ctx, wg, mu, markFailed, listMachineContainers, src.Containers.ListMachineContainers, &snapshot.MachineContainers)
	}
	if src.Drops != nil {
		logs, apps := src.Drops.MachineLogDrops(), src.Drops.MachineAppDrops()
		mu.Lock()
		snapshot.MachineLogDrops, snapshot.MachineAppDrops = logs, apps
		mu.Unlock()
	}
}

// queryInto 另起一条查，查到了写进 into（经 mu）；没查到记一行日志，记成这一路（list）没查到
func queryInto[T any](ctx context.Context, wg *sync.WaitGroup, mu *sync.Mutex, markFailed func(list string), list string, query func(context.Context) (T, error), into *T) {
	wg.Go(func() {
		result, err := query(ctx)
		if err != nil {
			log.Warn("Dashboard "+list+" 查询失败", "err", err)
			markFailed(list)
			return
		}
		mu.Lock()
		*into = result
		mu.Unlock()
	})
}
