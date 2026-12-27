// atlhyper_master_v2/notifier/manager.go
// AlertManager 实现：装配告警来源、通知管道与发送器
package notifier

import (
	"context"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata" // 镜像里不一定有系统时区库：内嵌一份，MASTER_TIMEZONE 才可用

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/notifier/channel"
	"AtlHyper/atlhyper_master_v2/notifier/pipeline"
	"AtlHyper/atlhyper_master_v2/notifier/source"
	"AtlHyper/atlhyper_master_v2/notifier/template"
	"AtlHyper/common/logger"
)

var log = logger.Module("Notifier")

// Config 通知模块的依赖与参数
type Config struct {
	Repos  pipeline.Repos             // 通知各表的仓库
	SMTP   channel.SMTPSettingsReader // 全局发件设置（邮件接收人发送时读取）
	Events source.ClusterEventReader  // 持久化的 K8s Warning 事件（旧的逐条事件告警用）
	Agents source.AgentLister         // 各集群 Agent 的在线状态（心跳告警用）

	// PublicURL Master 的对外地址（MASTER_PUBLIC_URL）；空或不合法时通知里不带页面链接
	PublicURL string
	// Location 通知里时间的显示时区（由 MASTER_TIMEZONE 解析而来）；nil = UTC
	Location *time.Location
	// Language 此刻用哪种语言写（后台写作语言的设置）；nil = 默认语言
	Language template.LanguageSource

	HeartbeatCheckInterval time.Duration // 心跳检测间隔；0 = 30 秒
	HeartbeatOfflineAfter  time.Duration // 心跳多久没更新算离线；0 = 60 秒
	// HeartbeatEnabled 「Agent 失联」这项自带检测此刻开没开；nil = 开着
	HeartbeatEnabled func() bool
	// Telemetry 各集群监控数据断没断；nil = 不看
	Telemetry source.TelemetryGapReader
	// Missed 监控数据断着的那一段里坏过又好了的；nil = 不看
	Missed source.MissedReader
	// Clocks 各集群的时钟与主控差多少；nil = 不看
	Clocks source.ClockReader
	// TraceShare 各集群的链路只剩平时的几成；nil = 不看
	TraceShare source.TraceShareReader
	// TelemetryGapEnabled 「监控数据断了」这项自带检测此刻开没开；nil = 开着
	TelemetryGapEnabled func() bool
	// NodeAgents 各台节点上的 Agent 断没断；nil = 不看。NodeAgentEnabled 「节点的监控断了」此刻开没开；nil = 开着
	NodeAgents       source.NodeAgentReader
	NodeAgentEnabled func() bool
	// PlanWaitingEnabled 「方案等你处理」此刻开没开；nil = 开着
	PlanWaitingEnabled    func() bool
	K8sEventCheckInterval time.Duration // K8s 事件轮询间隔；0 = 30 秒

	// 以下两项只在测试里设置
	Sender               pipeline.Sender // nil = 按接收人的配置真实发送
	PipelineTickInterval time.Duration   // 0 = 1 秒
}

// Manager AlertManager 的实现
type Manager struct {
	pipeline  *pipeline.AlertPipeline
	incidents *source.IncidentSource
	heartbeat *source.HeartbeatSource
	telemetry *source.TelemetryGapSource
	notes     *source.DataNoteSource
	k8sEvents *source.K8sEventSource

	receivers receiverReader
	settings  pipeline.Repos // 读策略、规则、接收人（说明这起事件适用的通知策略用）
	renderer  *template.AlertRenderer
	sender    pipeline.Sender
}

// receiverReader 测试发送只需要按 id 取接收人
type receiverReader interface {
	GetByID(ctx context.Context, id int64) (*database.NotifyReceiver, error)
}

// NewAlertManager 创建通知模块（不启动任何协程，启动见 Start）
func NewAlertManager(cfg Config) (*Manager, error) {
	publicURL := sanitizePublicURL(cfg.PublicURL)
	if cfg.PublicURL != "" && publicURL == "" {
		log.Warn("MASTER_PUBLIC_URL 不是合法的 http(s) 地址，通知里不会带页面链接")
	}
	location := cfg.Location
	if location == nil {
		location = time.UTC
	}
	renderer, err := template.NewAlertRenderer(publicURL, location, cfg.Language)
	if err != nil {
		return nil, err
	}
	sender := cfg.Sender
	if sender == nil {
		sender = channel.NewReceiverSender(cfg.SMTP)
	}

	alertPipeline := pipeline.NewAlertPipeline(pipeline.Config{
		Repos:        cfg.Repos,
		Sender:       sender,
		Renderer:     renderer,
		TickInterval: cfg.PipelineTickInterval,

		PlanWaitingEnabled: cfg.PlanWaitingEnabled,
	})
	return &Manager{
		pipeline:  alertPipeline,
		incidents: source.NewIncidentSource(alertPipeline),
		heartbeat: source.NewHeartbeatSource(cfg.Agents, cfg.Repos.Alerts, alertPipeline, source.HeartbeatConfig{
			CheckInterval: cfg.HeartbeatCheckInterval,
			OfflineAfter:  cfg.HeartbeatOfflineAfter,
			Enabled:       cfg.HeartbeatEnabled,
		}),
		telemetry: source.NewTelemetryGapSource(cfg.Agents, cfg.Telemetry, cfg.Repos.Alerts, alertPipeline, source.TelemetryGapConfig{
			CheckInterval: cfg.HeartbeatCheckInterval,
			OfflineAfter:  cfg.HeartbeatOfflineAfter,
			Enabled:       cfg.TelemetryGapEnabled,
			Missed:        cfg.Missed,
		}),
		notes: source.NewDataNoteSource(cfg.Agents, cfg.Clocks, cfg.TraceShare, cfg.Repos.Alerts, alertPipeline, source.DataNoteConfig{CheckInterval: cfg.HeartbeatCheckInterval, Enabled: cfg.TelemetryGapEnabled,
			NodeAgents: cfg.NodeAgents, NodeAgentEnabled: cfg.NodeAgentEnabled}),
		k8sEvents: source.NewK8sEventSource(cfg.Events, cfg.Repos.Policy, cfg.Repos.Alerts, alertPipeline, source.K8sEventConfig{
			CheckInterval: cfg.K8sEventCheckInterval,
		}),
		receivers: cfg.Repos.Receivers,
		settings:  cfg.Repos,
		renderer:  renderer,
		sender:    sender,
	}, nil
}

// Start 先启动管道（恢复状态），再启动几个轮询来源。重复调用无效果
func (m *Manager) Start() error {
	if err := m.pipeline.Start(); err != nil {
		return err
	}
	if err := m.heartbeat.Start(); err != nil {
		return err
	}
	if err := m.telemetry.Start(); err != nil {
		return err
	}
	if err := m.notes.Start(); err != nil {
		return err
	}
	if err := m.k8sEvents.Start(); err != nil {
		return err
	}
	log.Info("通知模块已启动")
	return nil
}

// Stop 先停来源，再停管道。重复调用无效果
func (m *Manager) Stop() {
	if err := m.k8sEvents.Stop(); err != nil {
		log.Error("停止 K8s 事件告警来源失败", "err", err)
	}
	if err := m.notes.Stop(); err != nil {
		log.Error("停止时钟与链路采样的告警来源失败", "err", err)
	}
	if err := m.telemetry.Stop(); err != nil {
		log.Error("停止监控数据告警来源失败", "err", err)
	}
	if err := m.heartbeat.Stop(); err != nil {
		log.Error("停止心跳告警来源失败", "err", err)
	}
	m.pipeline.Stop()
	log.Info("通知模块已停止")
}

// notQueued 事件的一项变化没进管道（队列满或管道已停止）：不补发、不阻塞（回调在快照处理的主路径上），
// 每一条留一条 WARN，写明哪种变化、哪一起事件（不写内容）
func notQueued(queued bool, change, incidentID string) {
	if !queued {
		log.Warn("通知队列已满或管道已停止，这项事件变化没有入队，不会补发", "change", change, "incident", incidentID)
	}
}

// OnIncidentTransition 事件变化的订阅回调：只入队
func (m *Manager) OnIncidentTransition(transition aiops.IncidentTransition) {
	m.incidents.OnTransition(transition)
}

// OnIncidentLink 拓扑归并的关联变化：只入队
func (m *Manager) OnIncidentLink(link aiops.IncidentLink) {
	fingerprint := func(incidentID string) string {
		if incidentID == "" {
			return ""
		}
		return alert.IncidentFingerprint(incidentID)
	}
	notQueued(m.pipeline.SubmitLink(fingerprint(link.IncidentID), fingerprint(link.RootIncidentID), fingerprint(link.NearIncidentID), link.Subject), "link", link.IncidentID)
}

// OnIncidentImpacts 一起事件的被连带对象多了：只入队（源头那条的影响范围写上，不单独发）
func (m *Manager) OnIncidentImpacts(update aiops.IncidentAffectedUpdate) {
	notQueued(m.pipeline.SubmitAffected(alert.IncidentFingerprint(update.IncidentID), update.EntityKeys), "impacts", update.IncidentID)
}

// OnIncidentCoGroup 同一时刻一起出问题的一组多了一个组员（组员的通知合成组的那一条），或组员的事件关闭了：只入队
func (m *Manager) OnIncidentCoGroup(member aiops.IncidentCoGroupMember) {
	if member.Closed {
		notQueued(m.pipeline.SubmitCoGroupMemberClosed(alert.IncidentFingerprint(member.IncidentID), alert.CoGroupFingerprint(member.GroupID)),
			"cogroup_member_closed", member.IncidentID)
		return
	}
	notQueued(m.pipeline.SubmitCoGroupMember(alert.IncidentFingerprint(member.IncidentID), alert.CoGroupFingerprint(member.GroupID),
		member.GroupID, member.Subject, member.Rule), "cogroup_member", member.IncidentID)
}

// OnIncidentActivity 事件处理的一步：只入队
func (m *Manager) OnIncidentActivity(activity aiops.IncidentActivity) {
	notQueued(m.pipeline.SubmitNotice(source.ActivityNotice(activity)), "activity", activity.IncidentID)
}

// TestReceiver 给指定接收人发一条测试消息。不经过管道：不产生告警，也不留送达记录
func (m *Manager) TestReceiver(ctx context.Context, receiverID int64) error {
	receiver, err := m.receivers.GetByID(ctx, receiverID)
	if err != nil {
		return err
	}
	if receiver == nil {
		return ErrReceiverNotFound
	}
	return m.sender.Send(ctx, receiver, m.renderer.RenderTest(receiver.Name, time.Now()))
}

// sanitizePublicURL 只接受带主机的 http / https 地址，去掉末尾的斜杠；其余一律当作没配
func sanitizePublicURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	return trimmed
}

var _ AlertManager = (*Manager)(nil)
