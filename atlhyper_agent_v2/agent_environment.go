package atlhyper_agent_v2

import (
	"AtlHyper/atlhyper_agent_v2/config"
	"AtlHyper/atlhyper_agent_v2/repository"
	chquery "AtlHyper/atlhyper_agent_v2/repository/ch/query"
	k8srepo "AtlHyper/atlhyper_agent_v2/repository/k8s"
	"AtlHyper/atlhyper_agent_v2/sdk"
	snapshotsvc "AtlHyper/atlhyper_agent_v2/service/snapshot"
)

// newEnvironmentWatcher 看这个集群是什么样；没有装遥测时只看 K8s 的
func newEnvironmentWatcher(cfg *config.AppConfig, k8sClient sdk.K8sClient, chClient sdk.ClickHouseClient) *snapshotsvc.EnvironmentWatcher {
	var data repository.StoredDataRepository
	if chClient != nil {
		data = chquery.NewStoredDataRepository(chClient)
	}
	return snapshotsvc.NewEnvironmentWatcher(k8srepo.NewEnvironmentRepository(k8sClient), data, snapshotsvc.CollectorSettings{
		LogNamespaces: cfg.ClickHouse.LogNamespaces(), Scrapes: cfg.ClickHouse.Scrapes(),
	}, nil)
}
