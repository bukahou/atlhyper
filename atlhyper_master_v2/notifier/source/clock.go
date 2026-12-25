// atlhyper_master_v2/notifier/source/clock.go
// 集群的时钟与主控差得多 → 告警：检测已经按差的这么多换算，照常判；但集群写的时刻（日志、链路、K8s 事件）都差这么多，看的人要知道
package source

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/clockdiff"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

const (
	// clockSteady 一直差着这么久才说：主控刚起来、刚对过时的一两份快照不算
	clockSteady = 5 * time.Minute
	// clockAgainAfter 说过之后这么久以内不再说（好了又差的也不说）
	clockAgainAfter = 24 * time.Hour
)

// ClockReader 各集群的时钟与主控差多少（clockdiff.Memory 满足）
type ClockReader interface {
	Current(clusterID string) (clockdiff.Diff, bool)
}

// AlertLookup 读一条告警现在的样子；没有时为 (nil, nil)
type AlertLookup interface {
	Get(ctx context.Context, fingerprint string) (*database.NotifyAlert, error)
}

// ClockConfig 检测配置
type ClockConfig struct {
	CheckInterval time.Duration // 检测间隔；0 = 30 秒
	Now           func() time.Time
	// Enabled 「监控数据断了」这项自带检测此刻开没开（同一个开关）；nil = 开着
	Enabled func() bool
}

// ClockSource 定期看各集群的时钟差多少：差过 clockdiff.Noticeable 说一次，不重复提醒，对好了不另说。自己不记说过没有，每轮从库里看
type ClockSource struct {
	agents    AgentLister
	clocks    ClockReader
	alerts    AlertLookup
	submitter AlertSubmitter
	config    ClockConfig

	mu      sync.Mutex
	running bool
	stopCh  chan struct{}
	done    chan struct{}
}

// NewClockSource 创建；clocks 为 nil 时什么都不做
func NewClockSource(agents AgentLister, clocks ClockReader, alerts AlertLookup, submitter AlertSubmitter, cfg ClockConfig) *ClockSource {
	if cfg.CheckInterval <= 0 {
		cfg.CheckInterval = 30 * time.Second
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &ClockSource{agents: agents, clocks: clocks, alerts: alerts, submitter: submitter, config: cfg}
}

// Start 启动检测协程。重复调用无效果
func (s *ClockSource) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running || s.clocks == nil {
		return nil
	}
	s.running = true
	s.stopCh, s.done = make(chan struct{}), make(chan struct{})
	go runPeriodically(s.config.CheckInterval, s.stopCh, s.done, s.check)
	return nil
}

// Stop 停止检测协程并等它退出。重复调用无效果
func (s *ClockSource) Stop() error {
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
func (s *ClockSource) check() {
	agents, err := s.agents.ListAgents()
	if err != nil {
		log.Error("获取 Agent 列表失败，本轮不看时钟差多少", "err", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), sourceStoreTimeout)
	defer cancel()
	now := s.config.Now()
	for _, agent := range agents {
		diff, ok := s.clocks.Current(agent.ClusterID)
		if !ok || now.Sub(diff.JudgedAt) > clockSteady { // 好一阵没有新快照：不知道现在差多少
			continue
		}
		last, err := s.alerts.Get(ctx, alert.ClockFingerprint(agent.ClusterID))
		if err != nil {
			log.Error("读取时钟告警失败，这个集群本轮不看", "cluster", agent.ClusterID, "err", err)
			continue
		}
		switch firing := last != nil && last.Status == string(alert.StatusFiring); {
		case firing && !diff.Off():
			fixed := clockAlert(agent.ClusterID, diff, last.StartsAt)
			fixed.Status, fixed.Kind, fixed.EndsAt, fixed.Quiet = alert.StatusResolved, alert.KindResolved, &now, true
			submitAlert(s.submitter, fixed)
		case !firing && diff.Off() && now.Sub(diff.Since) >= clockSteady && (last == nil || now.Sub(last.StartsAt) >= clockAgainAfter) && (s.config.Enabled == nil || s.config.Enabled()):
			submitAlert(s.submitter, clockAlert(agent.ClusterID, diff, now))
		}
	}
}

func clockAlert(clusterID string, diff clockdiff.Diff, at time.Time) alert.Alert {
	a := alert.Alert{
		Fingerprint: alert.ClockFingerprint(clusterID),
		Source:      alert.SourceTelemetry,
		ClusterID:   clusterID,
		Severity:    alert.SeverityMedium,
		Status:      alert.StatusFiring,
		Kind:        alert.KindFiring,
		Details:     map[string]string{alert.DetailProblemSignal: alert.SignalClockOff, alert.DetailOnce: alert.SignalClockOff},
		StartsAt:    at,
	}
	code := alert.SummaryClockBehind
	if diff.Behind < 0 {
		code = alert.SummaryClockAhead
	}
	a.Say(alert.SummaryFacts{Code: code, Count: int(diff.Behind.Abs().Round(time.Second) / time.Second)})
	return a.Named()
}
