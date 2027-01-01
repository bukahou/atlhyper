// agent_machines.go 不在 K8s 里的机器：指标、脚本、容器从哪里查，超过上限没有存下来的有多少问谁。

package atlhyper_station

import (
	"AtlHyper/atlhyper_station/repository"
	chquery "AtlHyper/atlhyper_station/repository/ch/query"
	sdkpkg "AtlHyper/atlhyper_station/sdk"
	snapshotsvc "AtlHyper/atlhyper_station/service/snapshot"
)

func machineSources(client sdkpkg.ClickHouseClient, metrics repository.MetricsQueryRepository, drops snapshotsvc.MachineDrops) snapshotsvc.MachineSources {
	return snapshotsvc.MachineSources{
		Metrics:    metrics,
		Scripts:    chquery.NewMachineScriptRepository(client),
		Containers: chquery.NewMachineContainerRepository(client),
		Drops:      drops,
	}
}
