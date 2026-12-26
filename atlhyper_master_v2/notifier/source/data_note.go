// atlhyper_master_v2/notifier/source/data_note.go
// 监控数据的几件事 → 告警，各说一次就够：检测都已经换算过、照常判，但看数的人要知道。
//   - 集群的时钟与主控差得多：日志、链路、K8s 事件上写的时刻都差这么多
//   - 一台节点的时钟与别的机器差得多：那台上写的时刻都差这么多
//   - 链路只剩平时的几成，多半是采样改了：请求数、失败数都跟着少
package source

import (
	"context"
	"math"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/clockdiff"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

const (
	// noteSteady 一直这样这么久才说：主控刚起来、刚对过时的一两份快照不算
	noteSteady = 5 * time.Minute
	// noteAgainAfter 说过之后这么久以内不再说（好了又这样的也不说）
	noteAgainAfter = 24 * time.Hour
)

// ClockReader 各集群的时钟与主控差多少（clockdiff.Memory 满足）
type ClockReader interface {
	Current(clusterID string) (clockdiff.Diff, bool)
}

// NodeClockReader 各台节点的时钟与别的机器差多少（clockdiff.Memory 满足）；ClockReader 同时满足它时才看
type NodeClockReader interface {
	Nodes(clusterID string) []clockdiff.NodeDiff
}

// TraceShareReader 各集群的链路只剩平时的几成（aiops 引擎满足）；没有这回事时 ok 为假
type TraceShareReader interface {
	TracesKept(clusterID string) (kept aiops.TracesKept, ok bool)
}

// AlertLookup 读一条告警现在的样子；没有时为 (nil, nil)
type AlertLookup interface {
	Get(ctx context.Context, fingerprint string) (*database.NotifyAlert, error)
}

// DataNoteConfig 检测配置
type DataNoteConfig struct {
	CheckInterval time.Duration // 检测间隔；0 = 30 秒
	Now           func() time.Time
	// Enabled 「监控数据断了」这项自带检测此刻开没开（同一个开关）；nil = 开着
	Enabled func() bool
}

// DataNoteSource 定期看各集群的这两件事：说一次，不重复提醒，好了不另说。自己不记说过没有，每轮从库里看
type DataNoteSource struct {
	agents    AgentLister
	clocks    ClockReader
	traces    TraceShareReader
	alerts    AlertLookup
	submitter AlertSubmitter
	config    DataNoteConfig

	// calm 上一轮看过没有在持续、也没有这回事的：不用每轮都去读库（各台节点各有一条）
	calm map[string]bool

	mu      sync.Mutex
	running bool
	stopCh  chan struct{}
	done    chan struct{}
}

// NewDataNoteSource 创建；clocks、traces 为 nil 的那一件不看
func NewDataNoteSource(agents AgentLister, clocks ClockReader, traces TraceShareReader, alerts AlertLookup, submitter AlertSubmitter, cfg DataNoteConfig) *DataNoteSource {
	if cfg.CheckInterval <= 0 {
		cfg.CheckInterval = 30 * time.Second
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &DataNoteSource{agents: agents, clocks: clocks, traces: traces, alerts: alerts, submitter: submitter, config: cfg, calm: map[string]bool{}}
}

// Start 启动检测协程。重复调用无效果
func (s *DataNoteSource) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}
	s.running = true
	s.stopCh, s.done = make(chan struct{}), make(chan struct{})
	go runPeriodically(s.config.CheckInterval, s.stopCh, s.done, s.check)
	return nil
}

// Stop 停止检测协程并等它退出。重复调用无效果
func (s *DataNoteSource) Stop() error {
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

// dataNote 一个集群的一件事此刻怎么样
type dataNote struct {
	on    bool
	since time.Time
	alert alert.Alert // 说的话；StartsAt 由 check 写
}

// notesOf 这个集群现在知道的几件；不知道的不在里面
func (s *DataNoteSource) notesOf(clusterID string, now time.Time) (notes []dataNote) {
	if s.clocks != nil {
		if diff, ok := s.clocks.Current(clusterID); ok && now.Sub(diff.JudgedAt) <= noteSteady { // 好一阵没有新快照：不知道现在差多少
			code := alert.SummaryClockBehind
			if diff.Behind < 0 {
				code = alert.SummaryClockAhead
			}
			notes = append(notes, dataNote{diff.Off(), diff.Since, noteAlert(clusterID, alert.ClockFingerprint(clusterID), alert.SignalClockOff,
				alert.SummaryFacts{Code: code, Count: int(diff.Behind.Abs().Round(time.Second) / time.Second)})})
		}
	}
	if nodes, ok := s.clocks.(NodeClockReader); ok {
		for _, diff := range nodes.Nodes(clusterID) {
			code := alert.SummaryNodeClockBehind
			if diff.Behind < 0 {
				code = alert.SummaryNodeClockAhead
			}
			notes = append(notes, dataNote{diff.Off(), diff.Since, nodeNote(clusterID, diff.Node, alert.NodeClockFingerprint(clusterID, diff.Node), alert.SignalNodeClockOff,
				alert.SummaryFacts{Code: code, Count: int(diff.Behind.Abs().Round(time.Second) / time.Second)})})
		}
	}
	if s.traces != nil {
		kept, on := s.traces.TracesKept(clusterID)
		code, signal := alert.SummaryTracesSampled, alert.SignalTracesSampled
		if kept.Unsure {
			code, signal = alert.SummaryRequestsFewer, alert.SignalRequestsFewer
		}
		notes = append(notes, dataNote{on, kept.Since, noteAlert(clusterID, alert.SamplingFingerprint(clusterID), signal,
			alert.SummaryFacts{Code: code, Count: max(int(math.Round(100*kept.Share)), 1)})})
	}
	return notes
}

// check 一轮检测
func (s *DataNoteSource) check() {
	agents, err := s.agents.ListAgents()
	if err != nil {
		log.Error("获取 Station 列表失败，本轮不看时钟与链路采样", "err", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), sourceStoreTimeout)
	defer cancel()
	now := s.config.Now()
	for _, agent := range agents {
		for _, note := range s.notesOf(agent.ClusterID, now) {
			if !note.on && s.calm[note.alert.Fingerprint] {
				continue
			}
			last, err := s.alerts.Get(ctx, note.alert.Fingerprint)
			if err != nil {
				log.Error("读取告警失败，这一件本轮不看", "fingerprint", note.alert.Fingerprint, "err", err)
				continue
			}
			firing := last != nil && last.Status == string(alert.StatusFiring)
			s.calm[note.alert.Fingerprint] = !firing && !note.on
			switch {
			case firing && !note.on:
				a := note.alert
				a.StartsAt, a.Status, a.Kind, a.EndsAt, a.Quiet = last.StartsAt, alert.StatusResolved, alert.KindResolved, &now, true
				if facts := alert.ParseSummaryFacts(last.SummaryFacts); facts != nil && facts.Code == alert.SummaryRequestsFewer { // 可能是真的断过：好了也说一声
					a.Quiet, a.Details[alert.DetailProblemSignal], a.Details[alert.DetailOnce] = false, alert.SignalRequestsFewer, alert.SignalRequestsFewer
					a = a.Named()
					a.Say(alert.SummaryFacts{Code: alert.SummaryRequestsBack})
				}
				submitAlert(s.submitter, a)
			case !firing && note.on && now.Sub(note.since) >= noteSteady && (last == nil || now.Sub(last.StartsAt) >= noteAgainAfter) && (s.config.Enabled == nil || s.config.Enabled()):
				note.alert.StartsAt = now
				submitAlert(s.submitter, note.alert)
			}
		}
	}
}

// nodeNote 说的是一台节点的
func nodeNote(clusterID, node, fingerprint, signal string, facts alert.SummaryFacts) alert.Alert {
	a := noteAlert(clusterID, fingerprint, signal, facts)
	subject := aiops.EntityKey(aiops.ClusterScope, "node", node)
	a.Labels = map[string]string{alert.LabelSubject: subject, alert.LabelSubjectType: "node"}
	return a.Named()
}

func noteAlert(clusterID, fingerprint, signal string, facts alert.SummaryFacts) alert.Alert {
	a := alert.Alert{
		Fingerprint: fingerprint,
		Source:      alert.SourceTelemetry,
		ClusterID:   clusterID,
		Severity:    alert.SeverityMedium,
		Status:      alert.StatusFiring,
		Kind:        alert.KindFiring,
		Details:     map[string]string{alert.DetailProblemSignal: signal, alert.DetailOnce: signal},
	}
	a.Say(facts)
	return a.Named()
}
