package query

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// withAPMWindow 用按时间窗查到的链路统计覆盖快照里的那份（见 model.APMWindow.Apply）
func withAPMWindow(snap *cluster.ClusterSnapshot, win *model.APMWindow) *cluster.ClusterSnapshot {
	return win.Apply(snap)
}

// apmUnread 这一页的链路统计取自快照（没有按时间窗现查），而快照里这一路没查到：不能当成一个服务都没有
func apmUnread(snap *cluster.ClusterSnapshot, win *model.APMWindow, signal string) bool {
	return (win == nil || win.Services == nil) && snap.OTel.Unread(signal)
}

// apmDataWindow 这一页的链路统计取的哪段时间，终点是数据的时刻：现查的按查的时刻；用快照的（最近 15 分钟）按快照采集的时刻，
// ⛔ 不写成现在。统计取自快照、只有曲线是现查的，按两者里更早的
func apmDataWindow(snap *cluster.ClusterSnapshot, win *model.APMWindow) model.DataWindow {
	asOf := snap.FetchedAt
	if asOf.IsZero() {
		asOf = time.Now()
	}
	fromSnapshot := model.WindowLast(int(apm.SnapshotWindow/time.Minute), asOf)
	if win == nil || win.Range == nil || win.Services == nil && fromSnapshot.To.Before(win.Range.To) {
		return fromSnapshot
	}
	return *win.Range
}
