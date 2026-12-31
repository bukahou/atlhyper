package alertcond

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/model"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/probe"
)

// 自带检测「从外面打不开」「证书快到期」：每个对外域名各有一条隐含的条件，与用户条件同一个推进函数（持续、开事件或并进、
// 回到线内一段时间进入恢复观察、观察期满关闭、复发）、同一份读数（落在域名背后第一个服务的入口上）。
// 「从外面打不开」进看连续失败够门槛，出要 ProbeRecoverSeconds 里每一次都打得开（见 recoveryOf）。
// 过没过线直接用探测模块的判断（ProbeHostStatus.Down / CertExpiring，与探测页、SLO 页同一个），不另写阈值。
// 开关关着时不开新的；已开的照真实读数走完（恢复观察中不再复发）。域名从路由删掉按「条件删了」处理（回到线内）

// builtinSpec 一项自带检测
type builtinSpec struct {
	key      model.DetectorKey
	metric   string // 读数（与用户的探测条件同一种，证据与故障链按它写）
	severity string
	breached func(st *model.ProbeHostStatus) bool
	known    func(st *model.ProbeHostStatus) bool // 这一项这一轮有没有读数
	value    func(st *model.ProbeHostStatus) int
	outside  bool // 说的是外面的机器：不看域名、路由与探测（machines.go、machine_items.go）
}

var builtinSpecs = []builtinSpec{
	{key: model.DetectorProbeUnreachable, metric: "probe.consecutive_failures", severity: severity.Critical,
		breached: func(st *model.ProbeHostStatus) bool { return st.Down },
		known:    func(st *model.ProbeHostStatus) bool { return st.Known },
		value:    func(st *model.ProbeHostStatus) int { return st.ConsecutiveFailures }},
	{key: model.DetectorCertExpiring, metric: "probe.cert_days_left", severity: severity.Medium,
		breached: func(st *model.ProbeHostStatus) bool { return st.CertExpiring },
		known:    func(st *model.ProbeHostStatus) bool { return st.Known && st.CertKnown }, // 这次没拿到证书（如握手失败）：不判
		value:    func(st *model.ProbeHostStatus) int { return st.CertDaysLeft }},
}

func specOf(key string) (builtinSpec, bool) {
	for _, s := range machineSpecs {
		if string(s.key) == key {
			return s, true
		}
	}
	for _, s := range builtinSpecs {
		if string(s.key) == key {
			return s, true
		}
	}
	return builtinSpec{}, false
}

// DetectorGate 自带检测此刻开没开（detector.Gate 满足）
type DetectorGate interface {
	Enabled(key model.DetectorKey) bool
}

// AgentLister 各集群 Agent 的在线状态（datahub.Store 满足）：只看在线集群的路由开新的（离线时没有新的探测结果）
type AgentLister interface {
	ListAgents() ([]agentmodel.AgentInfo, error)
}

// SetDetectors 接上两项自带检测的开关与集群清单；没接上时自带检测不开事件（用户条件照常）
func (s *Service) SetDetectors(gate DetectorGate, agents AgentLister) {
	s.gate, s.agents = gate, agents
}

// builtinID 进度表与内存里的键（只当主键用，⛔ 不从里面解析；哪一项、哪个域名另有字段）
func builtinID(key, clusterID, host string) string {
	return "detector:" + key + ":" + clusterID + ":" + host
}

// builtinItem 一轮里要判的一条自带条件
type builtinItem struct {
	spec      builtinSpec
	clusterID string
	host      string
	routed    bool                  // 还在路由里（不知道路由时为真：没有读数，计时断开）
	silent    *aiops.MachineSilence // 机器没有声音了的：现在的样子；都回来了为 nil
	item      *machineItem          // 机器上的一样东西的；别的为 nil
}

// builtinItems 这一轮要判的：在线集群现在路由里的域名（开关开着的项）∪ 还有进度的自带条件
func (s *Service) builtinItems(views *readingViews) map[string]builtinItem {
	out := map[string]builtinItem{}
	if s.gate == nil || s.agents == nil {
		return out
	}
	routed := map[string]map[string]bool{} // 集群 → 现在路由里的域名（小写）；读不到快照的集群不在里面
	agents, err := s.agents.ListAgents()
	if err != nil {
		log.Warn("读 Station 列表失败，这一轮自带检测只接着判已有的", "err", err)
	}
	for _, a := range agents {
		if a.Status == agentmodel.StatusOffline {
			continue
		}
		cv := views.of(a.ClusterID)
		if cv.snap == nil {
			continue
		}
		hosts := routeHosts(cv.snap)
		routed[a.ClusterID] = hosts
		for _, spec := range builtinSpecs {
			if !s.gate.Enabled(spec.key) {
				continue
			}
			for h := range hosts {
				out[builtinID(string(spec.key), a.ClusterID, h)] = builtinItem{spec: spec, clusterID: a.ClusterID, host: h, routed: true}
			}
		}
	}
	for id, st := range s.states {
		if st.detector == nil {
			continue
		}
		if _, ok := out[id]; ok {
			continue
		}
		spec, ok := specOf(st.detector.Key)
		if !ok || spec.outside {
			continue
		}
		hosts, known := routed[st.clusterID]
		out[id] = builtinItem{spec: spec, clusterID: st.clusterID, host: st.detector.Target, routed: !known || hosts[strings.ToLower(st.detector.Target)]}
	}
	return out
}

// routeHosts 快照里的对外域名（小写；即 Agent 的探测清单）
func routeHosts(snap *cluster.ClusterSnapshot) map[string]bool {
	out := map[string]bool{}
	for _, r := range snap.EntryRoutes() {
		out[strings.ToLower(r.Host)] = true
	}
	return out
}

// builtinVerdict 一条自带条件这一轮的判断：探测状态读不到、这个域名没有结果时没有读数（不算恢复）
func (v *readingViews) builtinVerdict(it builtinItem) verdict {
	cv := v.of(it.clusterID)
	var st *model.ProbeHostStatus
	statuses := v.probeStatuses(it.clusterID, cv)
	for i := range statuses {
		if strings.EqualFold(statuses[i].Host, it.host) {
			st = &statuses[i]
			break
		}
	}
	if st == nil || !it.spec.known(st) {
		return verdict{}
	}
	rs := probeReadings([]model.ProbeHostStatus{*st}, cv.snap, model.ConditionTarget{Kind: model.ConditionTargetHost, Name: st.Host}, it.spec.metric)
	if len(rs) == 0 {
		return verdict{}
	}
	rs[0].value, rs[0].errorType = float64(it.spec.value(st)), st.LastErrorType
	if it.spec.key == model.DetectorCertExpiring {
		rs[0].certNotAfter = st.CertNotAfter
	}
	out := verdict{worst: rs[0], has: true, matched: 1, subjectKey: rs[0].entityKey}
	if it.spec.breached(st) {
		out.breached = rs
	}
	if sub, ok := cv.subjects[rs[0].entityKey]; ok && sub != "" {
		out.subjectKey = sub
	}
	return out
}

// stepBuiltins 判一轮自带条件（调用方持锁）：返回要发出的变化与还有进度的条目
// rest 是这一轮没有变化的条目，交给 reviewExpected
func (s *Service) stepBuiltins(ctx context.Context, views *readingViews, hosts openHosts, items map[string]builtinItem, now time.Time) (out []emit, kept []string, rest []stepped) {
	for _, id := range slices.Sorted(maps.Keys(items)) { // 同一轮开的几起按同样的先后编号、发出
		it := items[id]
		st := s.states[id]
		enabled := s.gate.Enabled(it.spec.key)
		if !enabled && (st == nil || st.phase == phaseIdle) {
			delete(s.states, id) // 关着时不开新的：还没有事件的不判、不留进度
			continue
		}
		if st == nil {
			st = &condState{clusterID: it.clusterID, detector: &aiops.DetectorTrigger{Key: string(it.spec.key), Target: it.host}}
			s.states[id] = st
		}
		before, raised := st.raise(it)
		var v verdict
		if it.item != nil {
			v = it.item.verdict(it.host)
		} else if it.spec.key == machineSpec.key {
			v = machineVerdict(it)
		} else if it.routed {
			v = views.builtinVerdict(it)
		}
		if it.spec.key == model.DetectorProbeUnreachable && len(v.breached) > 0 && s.entryExcused(it, views, int(v.worst.value)) {
			v = verdict{} // 当作没有读数，不开新的；已经开了的也不因此写成恢复
		}
		if !enabled && st.phase == phaseRecovering {
			v.breached = nil // 关着时恢复观察中不再复发，观察期满照常关闭
		}
		if v.has {
			st.detector.Value = int(v.worst.value)
			if it.silent != nil { // 都回来了之后留着最后一次的样子
				st.detector.Silent = &it.silent.SilentMachines
			}
			if it.item != nil {
				st.detector.NoteMachineItem(it.item.now, it.item.over)
			}
			if at, err := time.Parse(time.RFC3339, v.worst.certNotAfter); err == nil {
				st.detector.NotAfter = at
			}
			if st.detector.Reason = ""; it.spec.key == model.DetectorProbeUnreachable && v.worst.errorType == probe.ErrorCertExpired {
				st.detector.Reason = v.worst.errorType
			}
		}
		c := &model.AlertCondition{ID: id, ClusterID: it.clusterID, Source: model.ConditionSourceProbe,
			Target: model.ConditionTarget{Kind: model.ConditionTargetHost, Name: it.host}, Metric: it.spec.metric,
			Severity: st.severity, Enabled: it.routed}
		s.refreshExpected(st)
		st.hostGone = hosts.ended(st)
		emits, drop := st.step(now, c, v, nil, hosts.lookup(st, id, c, v, now), s.planFor(ctx, st, c, now))
		if raised && len(emits) == 0 && st.phase == phaseFiring {
			up := st.emit(aiops.TransitionSeverityRaised, now, c, v, nil)
			up.transition.PreviousSeverity = before
			emits = []emit{up}
		}
		out = append(out, emits...)
		if drop {
			delete(s.states, id)
			continue
		}
		if len(emits) == 0 {
			rest = append(rest, stepped{st: st, c: c, v: v})
		}
		kept = append(kept, id)
	}
	return out, kept, rest
}

// raise 这一轮多重：照那一项检测的，那样东西自己说得出时按它的。开着的一起只升不降；升了一档 raised 为真，before 是原来的
func (st *condState) raise(it builtinItem) (before string, raised bool) {
	now := it.spec.severity
	if it.item != nil && it.item.now != nil && it.item.now.Severity != "" {
		now = it.item.now.Severity
	}
	if st.phase == phaseIdle || st.severity == "" {
		st.severity = now
		return "", false
	}
	if before = st.severity; severity.AtLeast(before, now) {
		return before, false
	}
	st.severity = now
	return before, true
}

// entryExcused 从外面连着 failures 次打不开，是不是应该的：背后的服务全被人缩到了 0，或按人认下的错误率碰巧也会连着这么多次。
// 探测结果最多带最近 probe.MaxFailAfter 次，满了的不算碰巧
func (s *Service) entryExcused(it builtinItem, views *readingViews, failures int) bool {
	if s.entries == nil {
		return false
	}
	emptied, chance := 0, 0
	backends := hostBackends(views.of(it.clusterID).snap, it.host)
	for _, b := range backends {
		key := aiops.IngressEntityKey(b)
		if s.entries.EntryEmptied(it.clusterID, key) {
			emptied++
		}
		chance = max(chance, s.entries.EntryFailuresByChance(it.clusterID, key))
	}
	return len(backends) > 0 && emptied == len(backends) || failures <= chance && failures < probe.MaxFailAfter
}

// detectorSignalDetail 自带检测过线的一句（时间线与证据给人看；程序不读它）
func detectorSignalDetail(key string, value int) string {
	switch model.DetectorKey(key) {
	case model.DetectorProbeUnreachable:
		return "自带检测「从外面打不开」：连续 " + strconv.Itoa(value) + " 次探测失败"
	case model.DetectorMachineSilent:
		return "自带检测「机器没有声音了」：" + strconv.Itoa(value) + " 台没有数据"
	case model.DetectorScriptFailed:
		return "自带检测「脚本失败了」：最近一次跑失败了"
	case model.DetectorScriptLate:
		return "自带检测「脚本没按时跑」：过了该跑的时刻还没有跑"
	case model.DetectorContainerStopped:
		return "自带检测「容器停了」：停下来之后没有再起来"
	case model.DetectorDiskFilling:
		return "自带检测「盘快满了」：用到 " + strconv.Itoa(value) + "%"
	case model.DetectorCertExpiring:
		return "自带检测「证书快到期」：证书还剩 " + strconv.Itoa(value) + " 天，没有续期的迹象"
	}
	return "自带检测「" + key + "」过线"
}

// ownerOf 一起事件归哪条条件管：用户条件开的 = 条件编号；自带检测开的 = 它的键；系统发现的为空串
func ownerOf(inc *aiops.Incident) string {
	switch {
	case inc.Detector != nil:
		return builtinID(inc.Detector.Key, inc.ClusterID, inc.Detector.Target)
	default:
		return inc.ConditionID
	}
}
