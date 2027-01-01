// atlhyper_master_v2/notifier/source/telemetry_gap.go
// 监控数据断了 → 告警：采集器停了，或存监控数据的库查不了。断着的时候服务一层的检测是瞎的，不说就没人知道
package source

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

const (
	// TelemetryGapNotifyAfter 最新一条数据旧到这么久才通知
	TelemetryGapNotifyAfter = 10 * time.Minute
	// TelemetryGapSteady 断的一侧：结论连着看到这么久才作数，防主控刚起来、Agent 刚回来时只凭一两份快照就发；
	// 恢复的一侧：数据回来之后连着来了这么久才算，防断断续续时一来一回地发（断十几分钟、通两三分钟、又断的，算同一次）。
	// 取两个门槛的差：一直在看着的，断满 TelemetryGapNotifyAfter 时正好也看满了，不多等
	TelemetryGapSteady = TelemetryGapNotifyAfter - telemetrygap.StaleAfter
)

// TelemetryGapReader 各集群监控数据断没断（telemetrygap.Memory 满足）
type TelemetryGapReader interface {
	Current(clusterID string) (telemetrygap.State, bool)
}

// TelemetryGapConfig 检测配置
type TelemetryGapConfig struct {
	CheckInterval time.Duration // 检测间隔；0 = 30 秒
	OfflineAfter  time.Duration // Agent 心跳多久没更新算离线（与 HeartbeatConfig 同一个数）；0 = 60 秒
	Now           func() time.Time
	// Enabled 「监控数据断了」这项自带检测此刻开没开；nil = 开着。关着时不再触发，已经在持续的照常在恢复时结束
	Enabled func() bool
	// Missed 断着的那一段里坏过又好了的，数据回来之后回头看；nil = 不看
	Missed MissedReader
}

// TelemetryGapSource 定期看各集群的监控数据断没断。做法与 HeartbeatSource 相同：自己不记哪些告过警，每轮从库里看，
// 只在翻转时提交，主控重启不受影响。Agent 失联的集群跳过：失联那一条已经说了，断没断也看不出来
type TelemetryGapSource struct {
	agents    AgentLister
	telemetry TelemetryGapReader
	alerts    FiringAlertReader
	submitter AlertSubmitter
	config    TelemetryGapConfig
	missed    map[string]*missedLook // 集群 → 数据回来之后看到哪了；只有 check 用

	mu      sync.Mutex
	running bool
	stopCh  chan struct{}
	done    chan struct{}
}

// NewTelemetryGapSource 创建；telemetry 为 nil 时什么都不做
func NewTelemetryGapSource(agents AgentLister, telemetry TelemetryGapReader, alerts FiringAlertReader, submitter AlertSubmitter, cfg TelemetryGapConfig) *TelemetryGapSource {
	if cfg.CheckInterval <= 0 {
		cfg.CheckInterval = 30 * time.Second
	}
	if cfg.OfflineAfter <= 0 {
		cfg.OfflineAfter = 60 * time.Second
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &TelemetryGapSource{agents: agents, telemetry: telemetry, alerts: alerts, submitter: submitter, config: cfg, missed: map[string]*missedLook{}}
}

// Start 启动检测协程。重复调用无效果
func (s *TelemetryGapSource) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running || s.telemetry == nil {
		return nil
	}
	s.running = true
	s.stopCh, s.done = make(chan struct{}), make(chan struct{})
	go runPeriodically(s.config.CheckInterval, s.stopCh, s.done, s.check)
	return nil
}

// Stop 停止检测协程并等它退出。重复调用无效果
func (s *TelemetryGapSource) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return nil
	}
	s.running = false
	close(s.stopCh)
	<-s.done
	return nil
}

// check 一轮检测
func (s *TelemetryGapSource) check() {
	agents, err := s.agents.ListAgents()
	if err != nil {
		log.Error("获取 Station 列表失败，本轮不看监控数据断没断", "err", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), sourceStoreTimeout)
	defer cancel()
	firing, err := s.alerts.ListFiring(ctx)
	if err != nil { // 不知道哪些在持续就判断不了翻转：宁可晚一轮
		log.Error("读取持续中的告警失败，本轮不看监控数据断没断", "err", err)
		return
	}
	alerted := make(map[string]bool)
	since := make(map[string]time.Time) // 从什么时候断的
	for _, row := range firing {
		if row.Fingerprint == alert.TelemetryGapFingerprint(row.ClusterID) {
			alerted[row.ClusterID], since[row.ClusterID] = true, row.StartsAt
		}
	}
	now := s.config.Now()
	for _, agent := range agents {
		state, ok := s.telemetry.Current(agent.ClusterID)
		if !ok || !state.Fresh(now) || agentOffline(agent, now, s.config.OfflineAfter) {
			continue
		}
		switch isAlerted := alerted[agent.ClusterID]; {
		case state.NotInstalled && isAlerted:
			gone := telemetryBackAlert(agent.ClusterID, now, nil)
			gone.Quiet = true // 遥测卸掉了，不是数据回来了
			submitAlert(s.submitter, gone)
		case state.Broken && !isAlerted && now.Sub(state.Since) >= TelemetryGapSteady && now.Sub(state.LastDataAt) >= TelemetryGapNotifyAfter && (s.config.Enabled == nil || s.config.Enabled()):
			submitAlert(s.submitter, telemetryGapAlert(agent.ClusterID, state, now))
		case state.Broken || !isAlerted:
			delete(s.missed, agent.ClusterID)
		default: // 看数据来到了哪一刻，不看过了多久：停了头五分钟还不算断
			steady := state.LastDataAt.Sub(state.Since) - TelemetryGapSteady
			missed, told := s.lookBack(agent.ClusterID, state, since[agent.ClusterID], now, steady, firing)
			if steady < 0 || !told {
				continue
			}
			delete(s.missed, agent.ClusterID)
			submitAlert(s.submitter, telemetryBackAlert(agent.ClusterID, state.Since, missed))
		}
	}
}

func telemetryGapAlert(clusterID string, state telemetrygap.State, now time.Time) alert.Alert {
	how, summary := alert.TelemetryGapNoData, alert.SummaryTelemetryNoData
	if state.QueryFailed {
		how, summary = alert.TelemetryGapQueryFailed, alert.SummaryTelemetryFailed
	}
	a := alert.Alert{
		Fingerprint: alert.TelemetryGapFingerprint(clusterID),
		Source:      alert.SourceTelemetry,
		ClusterID:   clusterID,
		Severity:    alert.TelemetryGapSeverity,
		Status:      alert.StatusFiring,
		Kind:        alert.KindFiring,
		Details:     map[string]string{alert.DetailTelemetryGap: how},
		StartsAt:    state.LastDataAt,
	}
	a.Say(alert.SummaryFacts{Code: summary, Since: state.LastDataAt, At: now})
	return a.Named()
}

func telemetryBackAlert(clusterID string, at time.Time, missed []aiops.MissedTrouble) alert.Alert {
	a := alert.Alert{
		Fingerprint: alert.TelemetryGapFingerprint(clusterID),
		Source:      alert.SourceTelemetry,
		ClusterID:   clusterID,
		Severity:    alert.TelemetryGapSeverity,
		Status:      alert.StatusResolved,
		Kind:        alert.KindResolved,
		EndsAt:      &at,
	}
	a.Say(alert.SummaryFacts{Code: alert.SummaryTelemetryBack, Count: len(missed), Missed: missed[:min(len(missed), alert.MissedListed)]})
	return a.Named()
}
