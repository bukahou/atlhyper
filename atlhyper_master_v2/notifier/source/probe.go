// atlhyper_master_v2/notifier/source/probe.go
// 外部探测 → 告警：入口从外面打不开（连续失败够次数）、证书快到期（且没有续期迹象）
package source

import (
	"AtlHyper/atlhyper_master_v2/database"
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

// ProbeStatusReader 每个域名的外部探测状态（probes.Service 满足）
type ProbeStatusReader interface {
	ProbeStatuses(ctx context.Context, clusterID string) ([]model.ProbeHostStatus, error)
}

// SnapshotReader 集群最新的快照（datahub.Store 满足）：快照里的对外路由就是 Agent 的探测清单
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// ProbeConfig 探测告警的配置
type ProbeConfig struct {
	CheckInterval time.Duration // 0 = 60 秒
	// Enabled 两项自带检测此刻开没开；nil = 都开。关着时不再触发新告警，已在持续的照常在恢复时结束
	Enabled func(model.DetectorKey) bool
	Now     func() time.Time
}

// ProbeSource 定期看各集群每个域名的探测状态，只在状态翻转时提交（与心跳来源同一个做法：
// 自己不记「告过警没有」，每轮从库里看持续中的告警，Master 重启后不受影响）。
// 这段时间没有探测结果的域名不判：没有数据不等于恢复，也不等于打不开，也不等于域名从路由删掉了
type ProbeSource struct {
	agents    AgentLister
	statuses  ProbeStatusReader
	snapshots SnapshotReader
	alerts    FiringAlertReader
	submitter AlertSubmitter
	config    ProbeConfig

	mu      sync.Mutex
	running bool
	stopCh  chan struct{}
	done    chan struct{}
}

// NewProbeSource 创建探测告警来源
func NewProbeSource(agents AgentLister, statuses ProbeStatusReader, snapshots SnapshotReader, alerts FiringAlertReader, submitter AlertSubmitter, cfg ProbeConfig) *ProbeSource {
	if cfg.CheckInterval <= 0 {
		cfg.CheckInterval = time.Minute
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &ProbeSource{agents: agents, statuses: statuses, snapshots: snapshots, alerts: alerts, submitter: submitter, config: cfg}
}

// Start 启动检测协程。重复调用无效果
func (s *ProbeSource) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}
	s.running = true
	s.stopCh, s.done = make(chan struct{}), make(chan struct{})
	go runPeriodically(s.config.CheckInterval, s.stopCh, s.done, s.check)
	log.Info("探测告警来源已启动", "interval", s.config.CheckInterval.String())
	return nil
}

// Stop 停止检测协程并等它退出。重复调用无效果
func (s *ProbeSource) Stop() error {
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

func (s *ProbeSource) enabled(key model.DetectorKey) bool {
	return s.config.Enabled == nil || s.config.Enabled(key)
}

// check 一轮检测：只看在线的集群（离线时没有新的探测结果，不判）
func (s *ProbeSource) check() {
	agents, err := s.agents.ListAgents()
	if err != nil {
		log.Error("获取 Agent 列表失败，本轮跳过", "err", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeCheckTimeout)
	defer cancel()
	firingRows, err := s.alerts.ListFiring(ctx)
	if err != nil {
		log.Error("读取持续中的告警失败，本轮跳过", "err", err)
		return
	}
	firing := map[string]bool{}
	firingByCluster := map[string][]*database.NotifyAlert{}
	for _, row := range firingRows {
		if row.Source == string(alert.SourceProbe) {
			firing[row.Fingerprint] = true
			firingByCluster[row.ClusterID] = append(firingByCluster[row.ClusterID], row)
		}
	}
	now := s.config.Now()
	for _, a := range agents {
		if a.Status == agentmodel.StatusOffline {
			continue
		}
		statuses, err := s.statuses.ProbeStatuses(ctx, a.ClusterID)
		if err != nil {
			log.Warn("读探测状态失败，这个集群本轮跳过", "cluster", a.ClusterID, "err", err)
			continue
		}
		probed := make(map[string]bool, len(statuses))
		for _, st := range statuses {
			probed[st.Host] = true
			s.judge(a.ClusterID, st, firing, now)
		}
		routed, ok := s.routeHosts(a.ClusterID)
		if !ok {
			continue // 不知道现在的路由：不判哪些域名被删了
		}
		s.resolveRemoved(a.ClusterID, probed, routed, firingByCluster[a.ClusterID], now)
	}
}

// routeHosts 集群现在的对外域名（最新快照里的路由，即 Agent 的探测清单；小写）。还没有快照或读不到时 ok=false
func (s *ProbeSource) routeHosts(clusterID string) (map[string]bool, bool) {
	if s.snapshots == nil {
		return nil, false
	}
	snap, err := s.snapshots.GetSnapshot(clusterID)
	if err != nil {
		log.Warn("读快照失败，这一轮不判域名是否已从路由删掉", "cluster", clusterID, "err", err)
		return nil, false
	}
	if snap == nil {
		return nil, false
	}
	out := map[string]bool{}
	for _, r := range snap.EntryRoutes() {
		out[strings.ToLower(r.Host)] = true
	}
	return out, true
}

// resolveRemoved 域名从路由删掉了（不在现在的路由里，也没有最近的探测结果）：它还在持续的告警发一次结束，不然会一直挂着。
// 「在不在清单里」按路由判，不按有没有探测结果判：采集断、Agent 的出口失败时结果会暂时一条都没有，那不是域名删了
func (s *ProbeSource) resolveRemoved(clusterID string, probed, routed map[string]bool, rows []*database.NotifyAlert, now time.Time) {
	for _, row := range rows {
		host, check := row.Details[alert.DetailProbeHost], row.Details[alert.DetailProbeCheck]
		if host == "" || check == "" || probed[host] || routed[strings.ToLower(host)] {
			continue
		}
		a := probeAlert(clusterID, model.ProbeHostStatus{Host: host}, check, alert.StatusResolved, now)
		a.Summary = host + " 已不在探测清单里（域名从路由里删掉了），这条告警结束"
		s.submitter.Submit(a)
	}
}

// probeCheckTimeout 一轮检测的上限（含经 Agent 的查询）
const probeCheckTimeout = 45 * time.Second

func (s *ProbeSource) judge(clusterID string, st model.ProbeHostStatus, firing map[string]bool, now time.Time) {
	if !st.Known {
		return
	}
	down := alert.ProbeFingerprint(clusterID, st.Host, alert.ProbeCheckUnreachable)
	switch {
	case st.Down && !firing[down] && s.enabled(model.DetectorProbeUnreachable):
		s.submitter.Submit(probeAlert(clusterID, st, alert.ProbeCheckUnreachable, alert.StatusFiring, now))
	case !st.Down && firing[down]:
		s.submitter.Submit(probeAlert(clusterID, st, alert.ProbeCheckUnreachable, alert.StatusResolved, now))
	}
	if !st.CertKnown {
		return // 这次没拿到证书（如握手失败）：证书那一项不判
	}
	cert := alert.ProbeFingerprint(clusterID, st.Host, alert.ProbeCheckCertExpiring)
	switch {
	case st.CertExpiring && !firing[cert] && s.enabled(model.DetectorCertExpiring):
		s.submitter.Submit(probeAlert(clusterID, st, alert.ProbeCheckCertExpiring, alert.StatusFiring, now))
	case !st.CertExpiring && firing[cert]:
		s.submitter.Submit(probeAlert(clusterID, st, alert.ProbeCheckCertExpiring, alert.StatusResolved, now))
	}
}

// probeAlert 打不开是 critical（用户进不来），证书快到期是 medium（还有几天）
func probeAlert(clusterID string, st model.ProbeHostStatus, check string, status alert.Status, now time.Time) alert.Alert {
	a := alert.Alert{
		Fingerprint: alert.ProbeFingerprint(clusterID, st.Host, check),
		Source:      alert.SourceProbe,
		ClusterID:   clusterID,
		Status:      status,
		Kind:        alert.KindFiring,
		Labels:      map[string]string{alert.LabelSubject: st.Host, alert.LabelSubjectType: "domain"},
		Details:     map[string]string{alert.DetailProbeCheck: check, alert.DetailProbeHost: st.Host},
		StartsAt:    now,
	}
	switch check {
	case alert.ProbeCheckUnreachable:
		a.Severity, a.Title = alert.SeverityCritical, "从外面打不开"
		a.Summary = st.Host + " 连续 " + strconv.Itoa(st.ConsecutiveFailures) + " 次探测失败"
		a.Details[alert.DetailProbeFailures] = strconv.Itoa(st.ConsecutiveFailures)
		if st.LastErrorType != "" {
			a.Details[alert.DetailProbeError] = st.LastErrorType
		} else if st.LastStatusCode > 0 {
			a.Details[alert.DetailProbeError] = strconv.Itoa(st.LastStatusCode)
		}
	case alert.ProbeCheckCertExpiring:
		a.Severity, a.Title = alert.SeverityMedium, "证书快到期"
		a.Summary = st.Host + " 的证书还剩 " + strconv.Itoa(st.CertDaysLeft) + " 天，没有续期的迹象"
		a.Details[alert.DetailCertDaysLeft] = strconv.Itoa(st.CertDaysLeft)
		a.Details[alert.DetailCertNotAfter] = st.CertNotAfter
	}
	if status == alert.StatusResolved {
		a.Kind, a.EndsAt = alert.KindResolved, &now
		if check == alert.ProbeCheckUnreachable {
			a.Summary = st.Host + " 从外面打得开了"
		} else {
			a.Summary = st.Host + " 的证书已续期"
		}
	}
	return a
}
