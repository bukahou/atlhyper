package atlhyper_master_v2

import (
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// watchReleases 发布那一刻记下工作负载背后各服务平时的范围（之后一直拿它判变没变坏；快照回调在 Run 之后才开始），
// 之后由返回的 Watcher 看有没有变差、把结果写回那条发布
func watchReleases(rec *changes.ChangeRecorder, svc service.Service, db *database.DB, store datahub.Store, apm apmwindow.Querier, hours aiops.ServiceHourReader) *releasecompare.Watcher {
	rec.WithReleaseBaselines(releasecompare.NewReleaseBaselines(svc, svc))
	return releasecompare.NewReleaseWatcher(releasecompare.WatchDeps{Releases: db.ChangeEvents, Clusters: store, APM: apm, Hours: hours})
}
