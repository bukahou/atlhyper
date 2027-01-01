package releasecompare

import (
	"context"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
)

// UsualRanges 服务每项指标平时的范围（service.Query 满足；与服务详情的 ranges 同一份）
type UsualRanges interface {
	ServiceUsualRanges(ctx context.Context, clusterID, namespace, name string, env *string) ([]model.ServiceMetricRange, error)
}

// ReleaseBaselines 发布那一刻记下工作负载背后各服务平时的范围（changes.ReleaseBaselines 的实现）：
// 判变坏比哪几项（verdictMetrics）只在本包定义一处，记的与判的是同一份
type ReleaseBaselines struct {
	snapshots SnapshotReader
	ranges    UsualRanges
}

var _ changes.ReleaseBaselines = (*ReleaseBaselines)(nil)

// NewReleaseBaselines 创建；snapshots 认工作负载背后的服务，ranges 取它们现在（即发布那一刻）平时的范围
func NewReleaseBaselines(snapshots SnapshotReader, ranges UsualRanges) *ReleaseBaselines {
	return &ReleaseBaselines{snapshots: snapshots, ranges: ranges}
}

// workloadKinds 工作负载键里的类型（小写）→ K8s 的类型名
var workloadKinds = map[string]string{"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet"}

// UsualAtRelease 工作负载（键「命名空间/类型/名字」）背后的每个链路服务：错误率与 P99 平时的上沿、学没学完。
// 读不到快照返回 nil（不记）；背后认不出服务时返回空的 map（看过了）；某个服务取范围失败时跳过它（之后按判不了处理）
func (b *ReleaseBaselines) UsualAtRelease(ctx context.Context, clusterID, workloadKey string) map[string][]model.ReleaseUsualRange {
	snap, err := b.snapshots.GetSnapshot(ctx, clusterID)
	if err != nil || snap == nil {
		return nil
	}
	out := map[string][]model.ReleaseUsualRange{}
	namespace, typ, name := aiops.SplitEntityKey(workloadKey)
	kind, ok := workloadKinds[typ]
	if !ok {
		return out
	}
	for _, id := range serviceresolve.Of(snap).TracedIdentitiesOf(namespace, kind, name) { // 工作负载键里的是 K8s 命名空间；服务按 K8s 落点反查
		var env *string // 反查认出了环境就按它取；认不准时按这一轮的环境（与以前一样）
		if id.Env != "" {
			env = &id.Env
		}
		ranges, err := b.ranges.ServiceUsualRanges(ctx, clusterID, id.Namespace, id.Name, env)
		if err != nil {
			continue
		}
		service := id.Name // 记下的按服务名分（发布对比按服务名读，旧记录也是这样）
		byBaseline := map[string]model.ServiceMetricRange{}
		for _, r := range ranges {
			byBaseline[r.Metric] = r
		}
		recorded := []model.ReleaseUsualRange{}
		for _, m := range verdictMetrics {
			if r, ok := byBaseline[m.baseline]; ok {
				recorded = append(recorded, model.ReleaseUsualRange{Metric: m.name, High: r.High, Learning: r.Learning})
			}
		}
		if _, dup := out[service]; !dup { // 两个命名空间里同名的服务背后是同一个工作负载（少见）：记先排到的
			out[service] = recorded
		}
	}
	return out
}
