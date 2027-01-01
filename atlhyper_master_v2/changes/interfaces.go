// Package changes 变更记录：比对前后两份快照，发现发布、扩缩容、改配置、任务、封锁节点，写进 change_events。
//
// AtlHyper 自己下发的写指令不在这里记（指令历史就是它的来源），查询时由 service 层合并。
package changes

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// Keep 变更记录保留多久（主控的定期清理按它删）
const Keep = 30 * 24 * time.Hour

// Recorder 收到快照后比对并记录变更
type Recorder interface {
	// OnSnapshot 处理某个集群刚收到的快照；Master 启动后每个集群的第一份只作基线
	OnSnapshot(clusterID string)
}

// 变更的种类（与规格里的 ChangeKind 一致）
const (
	KindRollout        = "rollout"
	KindScale          = "scale"
	KindConfigChanged  = "config_changed"
	KindCronJobStarted = "cronjob_started"
	KindJobFinished    = "job_finished"
	KindNodeCordoned   = "node_cordoned"
	KindNodeUncordoned = "node_uncordoned"
	KindNodeRebooted   = "node_rebooted" // 节点重启（开机编号变了，或旧版 Agent 下内核版本变了）
	// KindNodeNICDown 节点的物理网卡断开过（内核的载波计数涨了，见 nic_drop.go）；不是谁改的，不写来源
	KindNodeNICDown    = "node_nic_down"
	KindCommand        = "command"          // AtlHyper 下发的写指令（来自指令历史）
	KindPlanExecuted   = "plan_executed"    // 方案下发完成、进入观察（来自方案的步骤）
	KindPlanRolledBack = "plan_rolled_back" // 方案没达标、已改回原值
	KindSettingChanged = "setting_changed"  // AtlHyper 自己的设置改了（来自审计记录）
	// KindPodImageChanged Pod 的镜像被就地改动（同一个 Pod 前后镜像不同），或主控启动时发现与模板不一致（image_drift.go）
	KindPodImageChanged = "pod_image_changed"
)

// Kinds 全部种类（筛选校验与页面的可选项）
var Kinds = []string{KindRollout, KindScale, KindConfigChanged, KindCronJobStarted, KindJobFinished, KindNodeCordoned, KindNodeUncordoned,
	KindNodeRebooted, KindNodeNICDown, KindCommand, KindPlanExecuted, KindPlanRolledBack, KindSettingChanged, KindPodImageChanged}

// 变更的来源
const (
	SourceK8s      = "k8s"
	SourceAtlHyper = "atlhyper"
)

// DetailUsualAtRelease 发布详情里「发布那一刻各服务平时的范围」那一项（链路服务名 → 各项的上沿），发布前后的对比按它判变没变坏
const DetailUsualAtRelease = "usualAtRelease"

// ReleaseBaselines 发布那一刻工作负载背后各服务平时的范围（releasecompare 提供：判变坏比哪几项由它定）。
// 返回 nil = 这次不记（读不到快照）；空的 map = 看过了、背后没有认得出的服务
type ReleaseBaselines interface {
	UsualAtRelease(ctx context.Context, clusterID, workloadKey string) map[string][]model.ReleaseUsualRange
}
