package maintenance

import (
	"errors"
	"time"

	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/atlhyper_master/store/database"
)

// Target 出问题的对象；整个集群失联的没有命名空间与主体
type Target struct {
	ClusterID, Namespace, Subject string
}

// Match 盖住一次问题的时段与它的那一次
type Match struct {
	Window     *database.MaintenanceWindow
	Occurrence Occurrence
}

// Covering 从 since 开始、到 now 还在的一次问题，被哪条时段盖住：范围对得上，且 since 与 now 落在时段的同一次里
// （时段开始前就有的不算）。几条都盖住时取结束最晚的，其次编号最小的。没有为 nil。
// 有的时段算不出来（时区名认不出……）不挡别的，都没盖住时把它们的错误带出去
func Covering(windows []*database.MaintenanceWindow, target Target, since, now time.Time) (*Match, error) {
	var best *Match
	var failed []error
	for _, w := range windows {
		scope := subject.Scope{ClusterID: w.ClusterID, Namespace: w.Namespace, Subject: w.Subject}
		if !scope.Covers(target.ClusterID, target.Namespace, target.Subject) {
			continue
		}
		current, err := containing(w, since, now)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if current == nil {
			continue
		}
		if best == nil || current.EndsAt.After(best.Occurrence.EndsAt) ||
			(current.EndsAt.Equal(best.Occurrence.EndsAt) && w.ID < best.Window.ID) {
			best = &Match{Window: w, Occurrence: *current}
		}
	}
	if best != nil {
		return best, nil
	}
	return nil, errors.Join(failed...)
}
