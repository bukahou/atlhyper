package changes

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
)

var log = logger.Module("Changes")

// writeTimeout 一份快照比出来的变更写库的上限（在快照回调里同步执行，不能拖住后面的处理）
const writeTimeout = 5 * time.Second

// SnapshotSource 读集群的最新快照（datahub.Store 满足）
type SnapshotSource interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// ChangeRecorder 每个集群记住上一份快照的状态，新快照到了就比对、写库
type ChangeRecorder struct {
	source   SnapshotSource
	repo     database.ChangeEventRepository
	commands CommandFinder // 可选：认出 AtlHyper 下发的指令造成的变更
	// baselines 可选：发布那一刻记下工作负载背后各服务平时的范围
	baselines ReleaseBaselines
	now       func() time.Time
	newID     func() string

	// boots 可选：按开机编号 / 内核比出节点重启（node_boot.go）
	boots database.NodeBootRepository

	// images 可选：StatefulSet / DaemonSet 上次见到的镜像（last_images.go）
	images database.WorkloadImagesRepository

	// watch 可选：第一次收到一个集群的快照时记下「从这时开始看」；noted 已经记过（或已在库里）的集群
	watch WatchStarter
	noted map[string]bool

	mu         sync.Mutex
	prev       map[string]snapshotState
	bootStates map[string]*nodeBootState
	reboots    map[string][]aiops.NodeReboot     // 集群 → 最近比出来的节点重启
	lastImages map[string]map[string]savedImages // 集群 → 库里记着的
	nicDrops   map[string]nicDropCursors         // 集群 → 各网卡的断开记到了哪一次（nic_drop.go）
}

// NewChangeRecorder 创建变更记录器
func NewChangeRecorder(source SnapshotSource, repo database.ChangeEventRepository) *ChangeRecorder {
	return &ChangeRecorder{
		source: source,
		repo:   repo,
		now:    time.Now,
		newID:  func() string { return uuid.New().String() },
		prev:   map[string]snapshotState{},

		noted:      map[string]bool{},
		bootStates: map[string]*nodeBootState{},
		reboots:    map[string][]aiops.NodeReboot{},
		lastImages: map[string]map[string]savedImages{},
		nicDrops:   map[string]nicDropCursors{},
	}
}

// WithCommands 判来源时按指令历史认出 AtlHyper 下发的操作
func (r *ChangeRecorder) WithCommands(f CommandFinder) *ChangeRecorder {
	r.commands = f
	return r
}

// WatchStarter 记下从什么时候开始看一个集群；已经记过的不动（database.ClusterWatchRepository 满足）
type WatchStarter interface {
	Start(ctx context.Context, clusterID string, at time.Time) error
}

// WithWatchStart 第一次收到一个集群的快照时记下「从这时开始看」
func (r *ChangeRecorder) WithWatchStart(w WatchStarter) *ChangeRecorder {
	r.watch = w
	return r
}

// noteWatchStart 每个集群成功一次就不再写；没写成的下一份快照再试
func (r *ChangeRecorder) noteWatchStart(ctx context.Context, clusterID string) {
	r.mu.Lock()
	noted := r.watch == nil || r.noted[clusterID]
	r.mu.Unlock()
	if noted {
		return
	}
	if err := r.watch.Start(ctx, clusterID, r.now()); err != nil {
		log.Warn("记开始看这个集群的时刻失败，下一份快照再试", "cluster", clusterID, "err", err)
		return
	}
	r.mu.Lock()
	r.noted[clusterID] = true
	r.mu.Unlock()
}

// WithReleaseBaselines 发布那一刻记下工作负载背后各服务平时的范围（发布前后的对比之后一直拿它判），并标上「之后有没有变差还没算」
func (r *ChangeRecorder) WithReleaseBaselines(b ReleaseBaselines) *ChangeRecorder {
	r.baselines = b
	return r
}

// recordUsualAtRelease 发布的详情里记下当时的平时范围；别的种类、没接上、读不到时不记
func (r *ChangeRecorder) recordUsualAtRelease(ctx context.Context, clusterID, kind, entityKey string, detail map[string]any) {
	if kind != KindRollout || r.baselines == nil {
		return
	}
	if usual := r.baselines.UsualAtRelease(ctx, clusterID, entityKey); usual != nil {
		detail[DetailUsualAtRelease] = usual
	}
}

// releaseCheckOf 刚记下的发布等着看有没有变差（releasecompare.Watcher 接着算）；别的种类、没接上时为空串
func (r *ChangeRecorder) releaseCheckOf(kind string) string {
	if kind != KindRollout || r.baselines == nil {
		return ""
	}
	return model.ReleaseCheckPending
}

// OnSnapshot 比对并记录；读不到快照或写库失败只留日志，不影响快照的其他处理
func (r *ChangeRecorder) OnSnapshot(clusterID string) {
	snap, err := r.source.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		log.Warn("变更比对：读不到快照", "cluster", clusterID, "err", err)
		return
	}
	curr := newSnapshotState(snap)

	r.mu.Lock()
	prev, seen := r.prev[clusterID]
	var found []change
	traces := map[string]objectTrace{}
	if seen {
		found = diffStates(prev, curr)
		for _, c := range found {
			traces[c.entityKey] = curr.traceOf(c.entityKey)
		}
		curr = carryStale(prev, curr)
	} else {
		curr.jobsUnseen = curr.stale[staleJobs]
		curr.podsUnseen = !curr.podsKnown
	}
	// 第一份采到 Pod 的快照没有上一份可比：按库里最近的记录与模板比（baselinePodImages）
	podBaseline := curr.podsKnown && (!seen || prev.podsUnseen)
	r.prev[clusterID] = curr
	r.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	r.noteWatchStart(ctx, clusterID)
	// 节点重启按落库的上一次比：主控启动后的第一份也比得出（不当基线）
	if reboots := r.observeNodeBoots(ctx, clusterID, snap); len(reboots) > 0 {
		if err := r.repo.InsertBatch(ctx, reboots); err != nil {
			log.Error("节点重启写库失败，这一批没有记下", "cluster", clusterID, "count", len(reboots), "err", err)
		} else {
			log.Info("节点重启记成变更", "cluster", clusterID, "count", len(reboots))
		}
	}
	r.recordNICDrops(ctx, clusterID, snap)
	missedByImage := r.noteImages(ctx, clusterID, snap, !seen)
	if !seen {
		// 第一份只当基线；停机期间的发布，Deployment 按 ReplicaSet 补记，StatefulSet / DaemonSet 按上次见到的镜像
		if missed := append(r.baselineRollouts(ctx, clusterID, snap, curr.stale), missedByImage...); len(missed) > 0 {
			for i := range missed {
				r.originOfMissed(ctx, clusterID, &missed[i], curr.traceOf(missed[i].EntityKey))
			}
			if err := r.repo.InsertBatch(ctx, missed); err != nil {
				log.Error("补记停机期间的发布失败", "cluster", clusterID, "count", len(missed), "err", err)
			} else {
				log.Info("补记了停机期间的发布", "cluster", clusterID, "count", len(missed))
			}
		}
	}
	if podBaseline {
		found = append(found, r.baselinePodImages(ctx, clusterID, curr)...)
	}
	if len(found) == 0 {
		return
	}
	at := snap.FetchedAt
	if at.IsZero() {
		at = r.now()
	}
	events := make([]database.ChangeEvent, 0, len(found))
	for _, c := range found {
		c = r.origin(ctx, clusterID, originInput{change: c, since: c.since, until: at, trace: traces[c.entityKey], restartOnly: c.restartOnly})
		r.recordUsualAtRelease(ctx, clusterID, c.kind, c.entityKey, c.detail)
		events = append(events, database.ChangeEvent{
			ID: r.newID(), ClusterID: clusterID, At: at.UTC(), Kind: c.kind, EntityKey: c.entityKey,
			Detail: encodeDetail(c.detail), Actor: c.actor, Source: SourceK8s, Origin: c.origin, CommandID: c.commandID,
			ReleaseCheck: r.releaseCheckOf(c.kind),
		})
	}
	if err := r.repo.InsertBatch(ctx, events); err != nil {
		log.Error("变更写库失败，这一批没有记下", "cluster", clusterID, "count", len(events), "err", err)
	}
}

// originOfMissed 补记的发布也判来源：时刻是 ReplicaSet 的创建时间，前后各放余量（与快照比对同一套判据）
func (r *ChangeRecorder) originOfMissed(ctx context.Context, clusterID string, e *database.ChangeEvent, trace objectTrace) {
	detail := map[string]any{}
	_ = json.Unmarshal([]byte(e.Detail), &detail)
	c := r.origin(ctx, clusterID, originInput{change: change{kind: e.Kind, entityKey: e.EntityKey, detail: detail}, since: e.At, until: e.At, trace: trace})
	r.recordUsualAtRelease(ctx, clusterID, e.Kind, e.EntityKey, c.detail)
	e.Detail, e.Origin, e.Actor, e.CommandID, e.ReleaseCheck = encodeDetail(c.detail), c.origin, c.actor, c.commandID, r.releaseCheckOf(e.Kind)
}

func entityType(key string) string {
	_, t, _ := aiops.SplitEntityKey(key)
	return t
}

func entityName(key string) string {
	_, _, n := aiops.SplitEntityKey(key)
	return n
}

var _ Recorder = (*ChangeRecorder)(nil)
