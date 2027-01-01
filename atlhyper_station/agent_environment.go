package atlhyper_station

import (
	"AtlHyper/atlhyper_station/config"
	"AtlHyper/atlhyper_station/repository"
	checkquery "AtlHyper/atlhyper_station/repository/ch/query/check"
	k8srepo "AtlHyper/atlhyper_station/repository/k8s"
	"AtlHyper/atlhyper_station/sdk"
	snapshotsvc "AtlHyper/atlhyper_station/service/snapshot"
)

// newEnvironmentWatcher 看这个集群是什么样；没有装遥测时只看 K8s 的
func newEnvironmentWatcher(cfg *config.AppConfig, k8sClient sdk.K8sClient, chClient sdk.ClickHouseClient) *snapshotsvc.EnvironmentWatcher {
	var data repository.StoredDataRepository
	if chClient != nil {
		data = checkquery.NewStoredDataRepository(chClient)
	}
	return snapshotsvc.NewEnvironmentWatcher(k8srepo.NewEnvironmentRepository(k8sClient), data, snapshotsvc.CollectorSettings{
		LogNamespaces: cfg.ClickHouse.LogNamespaces(), Scrapes: cfg.ClickHouse.Scrapes(),
	}, nil)
}
