package atlhyper_master_v2

import (
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// newEntryPaths 入口路径，并告诉引擎从外面进来经过哪些组件：它们坏了、几个入口一起打不开时合成一件
func newEntryPaths(db *database.DB, store datahub.Store, engine aiops.Engine) *entrypath.Service {
	paths := entrypath.NewEntryPathService(db.EntryComponents, store, db.Cluster)
	engine.SetEntryComponents(paths)
	return paths
}
