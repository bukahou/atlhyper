package platformhealth

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// storeNames K8s 自己的数据存在哪、怎么叫。判法一样（API server 的健康检查里那一项就叫 etcd，后面是什么都答），
// 只有叫法不同：k3s 单机默认是 SQLite，写着 etcd 会让人去查一个不存在的东西
type storeNames struct {
	row, metric             string
	slow, failed, apiItself string // 原因码
	inWords                 string // 写进句子里的叫法，前后的空格一起
}

var (
	etcdNames = storeNames{row: model.PlatformRowEtcd, metric: aiops.MetricEtcd, inWords: " etcd ",
		slow: aiops.PlatformEtcdSlow, failed: aiops.PlatformEtcdFailed, apiItself: aiops.PlatformAPIUnhealthy}
	datastoreNames = storeNames{row: model.PlatformRowDatastore, metric: aiops.MetricDatastore, inWords: "集群数据库",
		slow: aiops.PlatformDatastoreSlow, failed: aiops.PlatformDatastoreFailed, apiItself: aiops.PlatformAPINotDatastore}
)

// datastoreCodes 写着 etcd 的几句换成哪一句；没列的两种都用
var datastoreCodes = map[string]string{
	model.PlatformEtcdOK: model.PlatformDatastoreOK, model.PlatformEtcdPending: model.PlatformDatastorePending, model.PlatformEtcdFailed: model.PlatformDatastoreFailed,
	model.PlatformEtcdSlow: model.PlatformDatastoreSlow, model.PlatformEtcdAPIUnhealthy: model.PlatformDatastoreAPIUnhealthy,
	model.PlatformEtcdMajority: model.PlatformDatastoreMajority, model.PlatformEtcdNodeDown: model.PlatformDatastoreNodeDown,
}

// names 这个集群的叫法
func (r round) names() storeNames {
	if r.datastore {
		return datastoreNames
	}
	return etcdNames
}

// named 一行换成这个集群的叫法
func (s storeNames) named(row model.PlatformRow) model.PlatformRow {
	row.Key = s.row
	if code, ok := datastoreCodes[row.Text.Code]; ok && s.row == model.PlatformRowDatastore {
		row.Text.Code = code
	}
	return row
}
