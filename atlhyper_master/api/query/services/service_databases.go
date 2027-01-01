package services

import (
	"AtlHyper/atlhyper_master/middleware/middlewareusers"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// databasesBehind 拓扑里的数据库节点是哪几套。caller 是调用方的节点编号，空串是全部服务；认不出、Station 没有报时为空
func databasesBehind(snap *cluster.ClusterSnapshot) func(caller, databaseNode string) []model.MiddlewareRef {
	if !middlewareusers.Known(snap) {
		return func(string, string) []model.MiddlewareRef { return nil }
	}
	users := middlewareusers.Of(snap)
	return func(caller, node string) []model.MiddlewareRef {
		return users.Refs(caller, node, snap.Middleware.Systems)
	}
}
