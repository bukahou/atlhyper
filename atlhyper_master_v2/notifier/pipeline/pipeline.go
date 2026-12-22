// atlhyper_master_v2/notifier/pipeline/pipeline.go
// 通知管道：告警入队 → 路由 → 静默 → 抑制 → 分组 → 重复提醒 → 发送与重试 → 送达记录。
// 说明类消息（认领、方案的结果）走旁边一条短路：跟着事件告警路由，直接成批次发出（见 notice.go）
//
// 并发模型：全部状态由一个后台协程独占，不加锁；发送在另外的协程里做，结果送回来由它记。外部只通过 Submit / SubmitDeferred 往有界队列里放东西，
// 放不进去就丢弃并计数 —— 调用方（快照处理主路径）永远不会被通知拖住。
package pipeline

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"sync/atomic"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/notifier/channel"
	"AtlHyper/atlhyper_master_v2/notifier/template"
	"AtlHyper/common/logger"
)

var log = logger.Module("NotifyPipeline")

const (
	defaultQueueSize    = 1024
	defaultTickInterval = time.Second
	// defaultSendConcurrency 同时在发的最多几条（每个接收人最多占一条）
	defaultSendConcurrency = 8
	// defaultStopGrace 停机时正在发的最多再等多久；sendAbortGrace 打断之后再等多久收结果
	defaultStopGrace = 10 * time.Second
	sendAbortGrace   = time.Second

	// storeTimeout 单次读写库的超时
	storeTimeout = 10 * time.Second
	// sendTimeout 单次发送的超时上限（各发送器自己还有更短的超时）
	sendTimeout = 45 * time.Second
	// retentionPeriod 送达记录、已结束的告警、已过期的静默的保留时间
	retentionPeriod = 30 * 24 * time.Hour
	// cleanupInterval 清理任务的间隔
	cleanupInterval = time.Hour
	// dropLogInterval 「队列已满」这条日志的最短间隔
	dropLogInterval = time.Minute
	// maxLastErrorLength 写进送达记录的错误信息的长度上限
	maxLastErrorLength = 500
	// noReceiverWarnWindow 「没有任何可用的接收人」这条日志，同一个集群的最短间隔
	noReceiverWarnWindow = 10 * time.Minute

	// SuppressedByClusterOffline 抑制原因：该集群的 Agent 离线告警正在持续
	SuppressedByClusterOffline = "cluster-offline"
	// SuppressedByRootIncident 抑制原因：拓扑归并里它归到的源头事件的告警正在持续
	SuppressedByRootIncident = "root-incident"
	// SuppressedByCoGroup 抑制原因：它与同一时刻一起出问题的几起归成了一组，通知合成组的那一条（见 cogroup.go）
	SuppressedByCoGroup = "co-group"
	// SuppressedByRootCovered 不再归在持续中的源头下面，但源头的通知已经把它列进影响范围（或它在源头下面时已经结束）：
	// 之前的变化不再单独补发，只有它自己的新变化才发
	SuppressedByRootCovered = "root-covered"
	// SuppressedByMaintenanceWindow 抑制原因：维护时段里才出的问题。只对不经过事件的两种来源（集群失联、K8s 事件）；
	// 事件的告警由事件自己的计划内标记管（见 maintenance.go）
	SuppressedByMaintenanceWindow = "maintenance-window"
)

// retryBackoff 发送失败后的重试间隔：30 秒、2 分钟、10 分钟；三次重试都失败即放弃
var retryBackoff = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute}

// Sender 把一条消息发给一个接收人。返回的错误不得带接收人的凭据
type Sender interface {
	Send(ctx context.Context, receiver *database.NotifyReceiver, msg *channel.Message) error
}

// Renderer 把一批告警渲染成发给某类接收人的一条消息
type Renderer interface {
	Render(receiverType string, items []template.Item, now time.Time) (*channel.Message, error)
	// RenderNotice 把一条说明渲染成发给某类接收人的一条消息
	RenderNotice(receiverType string, notice *alert.Notice, now time.Time) (*channel.Message, error)
}

// Repos 管道读写的仓库
type Repos struct {
	Policy     database.NotifyPolicyRepository
	Alerts     database.NotifyAlertRepository
	Deliveries database.NotifyDeliveryRepository
	Receivers  database.NotifyReceiverRepository
	Rules      database.NotifyRuleRepository
	Silences   database.NotifySilenceRepository
	Notices    database.NotifyNoticeRepository
	// Windows 维护时段（只读）；nil = 没有
	Windows MaintenanceWindowReader
	// Incidents 事件的当前状态（只读）：放出被源头压住的告警、写源头恢复通知里的影响对象之前核对；nil = 不核对
	Incidents IncidentStateReader
	// Clearing 进行中的事件风险是否已回落、在确认中（只读）：源头恢复通知里把这样的影响对象写成「已回落，确认中」；nil = 不分
	Clearing IncidentClearingReader
}

// IncidentStateReader 按事件号读事件（只用它的当前状态）；没有为 nil, nil
type IncidentStateReader interface {
	GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error)
}

// IncidentClearingReader 进行中（警告 / 事件中）的这起事件风险是否已降到清除门槛以下、正在等保持期进入恢复观察
// （与事件页「已回落，确认中」同一个判断）；是时返回回落的时刻
type IncidentClearingReader interface {
	IncidentClearingSince(clusterID, subjectKey, incidentID string) (time.Time, bool)
}

// Config 管道的依赖与参数。时钟与发送器可替换，便于测试
type Config struct {
	Repos    Repos
	Sender   Sender
	Renderer Renderer
	// Now 时钟；nil = time.Now
	Now func() time.Time
	// QueueSize 入队队列的容量；0 = 1024
	QueueSize int
	// TickInterval 后台协程多久跑一轮（分组到期、重试、重复提醒都在这一轮里检查）；0 = 1 秒
	TickInterval time.Duration
	// SendConcurrency 同时在发的批次数上限；0 = 8
	SendConcurrency int
}

// submission 队列里的一项：一条告警、一个「拿到当前策略后再产出告警」的构造函数、一条拓扑关联变化，或一条说明
type submission struct {
	alert    *alert.Alert
	build    func(policy *database.NotifyPolicy) (alert.Alert, bool)
	link     *linkUpdate
	affected *affectedUpdate
	coMember *coMemberUpdate
	notice   *alert.Notice
}

// linkUpdate 拓扑归并的关联变化：child 归到 root（root 为空 = 解除）。subject 是受影响事件的主体，用于源头消息的影响范围
type linkUpdate struct {
	child   string // 受影响事件的告警指纹
	root    string // 源头事件的告警指纹
	subject string
}

// AlertPipeline 通知管道
type AlertPipeline struct {
	repos           Repos
	sender          Sender
	renderer        Renderer
	now             func() time.Time
	tickInterval    time.Duration
	sendConcurrency int

	// 后台发送：结果送回 results；cancelSends 打断还在发的（停机）
	results     chan sendResult
	sendCtx     context.Context
	cancelSends context.CancelFunc
	stopGrace   time.Duration

	queue       chan submission
	dropped     atomic.Uint64
	lastDropLog atomic.Int64 // 上一次记「队列已满」日志的时刻（UnixNano）

	lifecycle sync.Mutex
	started   bool
	stopped   atomic.Bool
	stopCh    chan struct{}
	done      chan struct{}

	// 以下状态由后台协程独占（测试里由测试协程独占），不加锁
	alerts        map[string]*alertState   // 持续中的告警，以及恢复通知还没发出去的已结束告警
	groups        map[groupKey]*groupState // 分组：同一条规则 + 同一个集群
	batches       map[string]*batchState   // 还没有定论的批次（待发 / 等重试）
	batchSeq      int                      // 批次的创建序号，保证处理顺序稳定
	sending       map[int64]bool           // 正在给哪些接收人发（各一条）
	lastCleanupAt time.Time

	// inhibitors 拓扑归并：受影响告警指纹 → 归到的源头（与受影响主体）。源头告警持续时，受影响告警被抑制
	inhibitors map[string]linkUpdate
	// rootImpacts 源头告警指纹 → 归到它下面过的受影响告警指纹 → 主体（关联解除后仍记着，源头恢复时写影响对象；见 root_cover.go）
	rootImpacts map[string]map[string]string
	// rootAffected 告警指纹 → 被这一起连带、自己没开事件的对象（源头那条的影响范围写上；见 affected.go）
	rootAffected map[string]*affectedEntry
	// coMembers 同一时刻一起出问题的一组：组员告警指纹 → 组（组员一律不单独发，组合成一条）。
	// 一组收尾后清掉，最多记 coMemberLimit 个（见 cogroup.go）
	coMembers     map[string]coMemberUpdate
	coMemberSeq   uint64
	coMemberLimit int

	// noReceiverWarnings 「没有任何可用的接收人」日志的限频（按集群）
	noReceiverWarnings *repeatLogLimiter
	// windowWarnings 「维护时段读不出来」日志的限频（每一轮都读）
	windowWarnings *repeatLogLimiter
}

// NewAlertPipeline 创建通知管道
func NewAlertPipeline(cfg Config) *AlertPipeline {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = defaultQueueSize
	}
	if cfg.TickInterval <= 0 {
		cfg.TickInterval = defaultTickInterval
	}
	if cfg.SendConcurrency <= 0 {
		cfg.SendConcurrency = defaultSendConcurrency
	}
	sendCtx, cancelSends := context.WithCancel(context.Background())
	return &AlertPipeline{
		repos:           cfg.Repos,
		results:         make(chan sendResult, cfg.SendConcurrency),
		sendCtx:         sendCtx,
		cancelSends:     cancelSends,
		stopGrace:       defaultStopGrace,
		sending:         make(map[int64]bool),
		sender:          cfg.Sender,
		renderer:        cfg.Renderer,
		now:             cfg.Now,
		tickInterval:    cfg.TickInterval,
		sendConcurrency: cfg.SendConcurrency,
		queue:           make(chan submission, cfg.QueueSize),
		stopCh:          make(chan struct{}),
		done:            make(chan struct{}),
		alerts:          make(map[string]*alertState),
		groups:          make(map[groupKey]*groupState),
		batches:         make(map[string]*batchState),
		inhibitors:      make(map[string]linkUpdate),
		rootImpacts:     make(map[string]map[string]string),
		rootAffected:    make(map[string]*affectedEntry),
		coMembers:       make(map[string]coMemberUpdate),
		coMemberLimit:   defaultCoMemberLimit,

		noReceiverWarnings: newRepeatLogLimiter(noReceiverWarnWindow, cfg.Now),
		windowWarnings:     newRepeatLogLimiter(noReceiverWarnWindow, cfg.Now),
	}
}

// Start 从库里恢复状态并启动后台协程。重复调用无效果
func (p *AlertPipeline) Start() error {
	p.lifecycle.Lock()
	defer p.lifecycle.Unlock()
	if p.started {
		return nil
	}
	p.started = true

	p.restoreFromStore()
	go p.loop()
	log.Info("通知管道已启动", "queueSize", cap(p.queue), "tickInterval", p.tickInterval.String())
	return nil
}

// Stop 停止后台协程并等它退出（正在发的等它们收尾，见 drainSends）。停止后不再接受新的告警；重复调用无效果
func (p *AlertPipeline) Stop() {
	p.lifecycle.Lock()
	defer p.lifecycle.Unlock()
	if !p.started || p.stopped.Load() {
		p.stopped.Store(true)
		return
	}
	p.stopped.Store(true)
	close(p.stopCh)
	<-p.done
	log.Info("通知管道已停止", "droppedTotal", p.dropped.Load())
}

func (p *AlertPipeline) loop() {
	defer close(p.done)
	ticker := time.NewTicker(p.tickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-p.stopCh:
			p.drainSends()
			return
		case r := <-p.results:
			p.afterSend(r)
		case item := <-p.queue:
			p.process(item)
		case <-ticker.C:
			p.tick()
		}
	}
}

// Submit 提交一条告警。只做入队，立即返回；队列满（或管道已停止）时丢弃并返回 false
func (p *AlertPipeline) Submit(a alert.Alert) bool {
	return p.offer(submission{alert: &a})
}

// SubmitDeferred 提交一个构造函数：后台协程读到当前策略后调用它，由它决定是否产出告警。
//
// 给「是否产生告警取决于策略」的来源用（事件告警的开关、警告级反复的阈值）：
// 调用方在快照处理主路径上，不能自己去读库
func (p *AlertPipeline) SubmitDeferred(build func(policy *database.NotifyPolicy) (alert.Alert, bool)) bool {
	return p.offer(submission{build: build})
}

// SubmitLink 提交一条拓扑归并的关联变化（root 为空 = 解除）。只做入队
func (p *AlertPipeline) SubmitLink(child, root, subject string) bool {
	return p.offer(submission{link: &linkUpdate{child: child, root: root, subject: subject}})
}

// SubmitCoGroupMember 提交一条组员变化：member 归进 group（同一时刻一起出问题的一组）。只做入队
func (p *AlertPipeline) SubmitCoGroupMember(member, group, representative, subject, rule string) bool {
	return p.offer(submission{coMember: &coMemberUpdate{member: member, group: group, representative: representative, subject: subject, rule: rule}})
}

// SubmitCoGroupMemberClosed 提交「组员的事件关闭了」：这一组整个收尾后组员表里清掉。只做入队
func (p *AlertPipeline) SubmitCoGroupMemberClosed(member, group string) bool {
	return p.offer(submission{coMember: &coMemberUpdate{member: member, group: group, closed: true}})
}

// Dropped 因队列已满（或管道已停止）而丢弃的提交总数
func (p *AlertPipeline) Dropped() uint64 { return p.dropped.Load() }

func (p *AlertPipeline) offer(item submission) bool {
	if p.stopped.Load() {
		p.recordDrop()
		return false
	}
	select {
	case p.queue <- item:
		return true
	default:
		p.recordDrop()
		return false
	}
}

// recordDrop 丢弃计数，并限频记日志：队列满往往是一阵一阵的，逐条记只会刷屏
func (p *AlertPipeline) recordDrop() {
	total := p.dropped.Add(1)
	current := time.Now().UnixNano()
	last := p.lastDropLog.Load()
	if current-last < int64(dropLogInterval) {
		return
	}
	if p.lastDropLog.CompareAndSwap(last, current) {
		log.Warn("通知队列已满或管道已停止，告警被丢弃", "droppedTotal", total, "logInterval", dropLogInterval.String())
	}
}

// process 处理队列里的一项：落成告警状态，然后对有变化的告警做路由
func (p *AlertPipeline) process(item submission) {
	if item.link != nil {
		// 只记下关联；抑制在下一轮定时检查里统一重新判断（同静默、集群离线）
		p.applyLink(*item.link)
		return
	}
	if item.affected != nil {
		p.applyAffected(*item.affected)
		return
	}
	if item.coMember != nil {
		p.applyCoMember(*item.coMember)
		return
	}
	now := p.now()
	current, err := p.loadSettings()

	if item.notice != nil {
		if err != nil {
			log.Error("读取通知配置失败，本条说明未发送", "incident", item.notice.IncidentID, "kind", item.notice.Kind, "err", err)
			return
		}
		p.dispatchNotice(*item.notice, current, now)
		return
	}

	incoming := item.alert
	if item.build != nil {
		if err != nil {
			log.Error("读取通知配置失败，本次事件变化未处理", "err", err)
			return
		}
		built, produced := item.build(current.policy)
		if !produced {
			return
		}
		incoming = &built
	}

	p.stampCoGroup(incoming)
	p.apply(*incoming, now, reoccurTimingOf(current))
	if err != nil {
		// 告警已经落下，待通知的标记还在：下一轮读到配置后再路由
		log.Error("读取通知配置失败，稍后重试路由", "err", err)
		return
	}
	p.routePending(current, now)
}

// tick 一轮定时检查
func (p *AlertPipeline) tick() {
	now := p.now()
	defer p.cleanupIfDue(now)
	p.pruneCoMembers() // 没有告警时也要清：从来没有告警的组只在这里收尾
	p.pruneRootImpacts()
	p.pruneRootAffected()
	if p.idle() {
		return
	}
	current, err := p.loadSettings()
	if err != nil {
		log.Error("读取通知配置失败，本轮跳过", "err", err)
		return
	}
	p.refreshHolds(current, now)
	p.syncCoGroups(now, reoccurTimingOf(current))
	p.scheduleRepeats(current, now)
	p.releaseHeldRecoveries(now)
	p.routePending(current, now)
	p.flushDueGroups(current, now)
	p.sendDueBatches(current, now)
	p.pruneIdleGroups(now)
}

// idle 没有任何告警、分组里没有待发内容、也没有待处理的批次
func (p *AlertPipeline) idle() bool {
	return len(p.alerts) == 0 && len(p.batches) == 0
}

// storeContext 读写库用的上下文
func (p *AlertPipeline) storeContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), storeTimeout)
}

// newBatchID 批次号：b- 加 16 位随机十六进制
func newBatchID() string {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "b-" + hex.EncodeToString([]byte(time.Now().Format("150405.000000")))
	}
	return "b-" + hex.EncodeToString(raw)
}
