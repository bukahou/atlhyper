package alertcond

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// previewVolumeStep 存储卷回放每格多长（用量变得慢；7 天 336 格，命名空间里所有 PVC 时最多 20 个）
const previewVolumeStep = 30 * time.Minute

// previewFullSlack 最早的数据比窗口开头晚这么多以内，算有整段历史：保留期的边界不齐，请求少的服务开头也会空几个小时
const previewFullSlack = 24 * time.Hour

// previewDataFrom 历史没有 PreviewDays 天那么长时，最早的数据是什么时候；够长、或一个点都没有时为 nil
func previewDataFrom(series [][]sample, now time.Time) *string {
	var earliest time.Time
	for _, one := range series {
		for _, sm := range one {
			if earliest.IsZero() || sm.at.Before(earliest) {
				earliest = sm.at
			}
		}
	}
	return model.WatchedWithin(earliest, now.Add(previewFullSlack-model.PreviewDays*24*time.Hour))
}
