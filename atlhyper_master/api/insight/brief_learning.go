package insight

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// learningFor 开始看一个集群之后多久以内算「刚开始看」：和平时比要先学满 aiops.ColdStartMinCount 次采样，快照十几到几十秒一份，约半小时到一小时
const learningFor = time.Hour

// learning 刚开始看这个集群：没有「平时」可比，不能说都在平时的范围内
func learning(ov *model.IncidentsOverview, now time.Time) bool {
	if ov == nil || ov.WatchedSince == nil {
		return false
	}
	since, err := time.Parse(time.RFC3339, *ov.WatchedSince)
	return err == nil && now.Sub(since) < learningFor
}
