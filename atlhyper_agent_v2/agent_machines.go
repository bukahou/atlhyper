// agent_machines.go 不在 K8s 里的机器：指标、脚本、容器从哪里查，日志没有存下来的有多少问谁。

package atlhyper_agent_v2

import (
	"AtlHyper/atlhyper_agent_v2/repository"
	chquery "AtlHyper/atlhyper_agent_v2/repository/ch/query"
	sdkpkg "AtlHyper/atlhyper_agent_v2/sdk"
	snapshotsvc "AtlHyper/atlhyper_agent_v2/service/snapshot"
)

func machineSources(client sdkpkg.ClickHouseClient, metrics repository.MetricsQueryRepository, drops snapshotsvc.MachineLogDrops) snapshotsvc.MachineSources {
	return snapshotsvc.MachineSources{
		Metrics:    metrics,
		Scripts:    chquery.NewMachineScriptRepository(client),
		Containers: chquery.NewMachineContainerRepository(client),
		Logs:       drops,
	}
}
