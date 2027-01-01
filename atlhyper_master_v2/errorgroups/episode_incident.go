package errorgroups

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// incidentMatcher 一轮合并里认一种错误属于哪起进行中的事件：对上事件的服务之后，挂不挂与 ErrorsOfIncident 同一个判断（attachTier）。
// 库里存的种类、各起事件的信号都只读主控自己的库，用到才读、一轮只读一次；⛔ 这里不经 Agent 查（每分钟一轮）
type incidentMatcher struct {
	snap   *cluster.ClusterSnapshot
	active []*aiops.Incident
	owners map[string]string // 进行中事件的被连带对象：实体键 → 事件号
	// stored 库里存的种类与盯着错误的条件事件；读不到为 nil
	stored func() *storedView
	// signals 一起事件的异常信号；读不到时 ok = false（与「没有信号」分开）
	signals func(incidentID string) (list []aiops.MemberSignal, ok bool)
	rounds  map[string]*incidentRound
}

// incidentRound 一起事件的这一轮：看哪一段起、哪些服务是它的、异常的是不是错误率
type incidentRound struct {
	from     time.Time
	services *incidentServices
}

// matcher 这个集群此刻的；进行中的事件或快照读不到时那一项为空（只按剩下的认）
func (s *Service) matcher(ctx context.Context, clusterID string) *incidentMatcher {
	m := &incidentMatcher{active: s.activeIncidents(ctx, clusterID), snap: s.snapshot(clusterID), rounds: map[string]*incidentRound{}}
	if s.incidents != nil {
		m.owners = s.incidents.ActiveImpactOwners(ctx, clusterID)
	}
	m.stored = sync.OnceValue(func() *storedView {
		v, err := s.loadStored(ctx, clusterID)
		if err != nil {
			log.Warn("读错误种类失败，这一轮不给回合记事件，下一轮再认", "cluster", clusterID, "err", err)
			return nil
		}
		return v
	})
	m.signals = func(id string) ([]aiops.MemberSignal, bool) {
		list, err := s.incidents.GetIncidentSignals(ctx, id)
		if err != nil {
			log.Warn("读事件的异常信号失败，这一轮不给回合记这起事件，下一轮再认", "cluster", clusterID, "incident", id, "err", err)
			return nil, false
		}
		return list, true
	}
	return m
}

// incidentOf 一种错误属于哪起进行中的事件：先认出错的服务自己；再认对端（调用别人那一段出错、不是调用方的问题时，
// 见 peerServiceOf）；再认「这个服务是某起事件的被连带对象」。对上了服务还要算这起事件的（attached）：
// 事件的服务没有错误率异常时，这一段之前就出现过的错误不算它的。都没有为空串
func (m *incidentMatcher) incidentOf(g *apm.ErrorGroupStat) string {
	if id := m.incidentOn(g, g.ErrorGroupKey); id != "" {
		return id
	}
	if peer, ok := peerServiceOf(m.snap, g); ok {
		if id := m.incidentOn(g, apm.ErrorGroupKey{Namespace: peer.Namespace, Service: peer.Name, Environment: peer.Env}); id != "" {
			return id
		}
	}
	if g.Namespace == "" {
		return ""
	}
	owner := ownerOfService(m.owners, g.Namespace, g.Service, g.Environment)
	for _, inc := range m.active {
		// 被连带的对象：调事件的服务失败的那些就是它被连带的原因，按错误率异常认；它自己的错误看这起事件里有没有错误率异常
		if inc.ID == owner && m.attached(inc, g, func(s *incidentServices) (of, errorRate bool) { return true, s.calls(g) || len(s.errorRate) > 0 }) {
			return inc.ID
		}
	}
	return ""
}

// incidentOn 主体就是 at 那个服务、g 又算它的那一起进行中事件；没有为空串
func (m *incidentMatcher) incidentOn(g *apm.ErrorGroupStat, at apm.ErrorGroupKey) string {
	for _, inc := range incidentsOf(m.snap, m.active, at.Namespace, at.Service, at.Environment) {
		if m.attached(inc, g, func(s *incidentServices) (of, errorRate bool) { return s.of(&apm.ErrorGroupStat{ErrorGroupKey: at}) }) {
			return inc.ID
		}
	}
	return ""
}

// incidentsOf 主体就是这个服务的进行中事件（规则见 serviceEntity.isService）
func incidentsOf(snap *cluster.ClusterSnapshot, active []*aiops.Incident, namespace, service, env string) []*aiops.Incident {
	workload := workloadOfService(snap, namespace, service)
	var out []*aiops.Incident
	for _, inc := range active {
		e := &serviceEntity{entityKey: inc.Subject, namespace: inc.SubjectNamespace, name: inc.SubjectName}
		if e.isService(snap, namespace, service, env, workload) {
			out = append(out, inc)
		}
	}
	return out
}

// attached g 算不算这起事件的（attachTier）。on 交回按哪个服务认：那个服务是不是事件的、异常的是不是错误率。
// 没有过去同一时段的次数可比（要经 Agent 查），平常就这么多的不分出来：错误率异常时照记，先后由 ErrorsOfIncident 排
func (m *incidentMatcher) attached(inc *aiops.Incident, g *apm.ErrorGroupStat, on func(*incidentServices) (of, errorRate bool)) bool {
	round, stored := m.roundOf(inc), m.stored()
	if round == nil || stored == nil {
		return false
	}
	fp := Fingerprint(g.ErrorGroupKey)
	first, _ := seenRange(g, fp, stored)
	of, errorRate := on(round.services)
	watched := sameKind(g, fp, func(fp string) bool { return stored.watching[fp] == inc.ID })
	return attachTier(stateInput{windowFrom: round.from, firstSeen: first, count: g.Count}, ClassOf(g.ErrorGroupKey), of, errorRate, watched) != attachUnrelated
}

// roundOf 一起事件的这一轮（看的那一段与调查、事件页同一个起点：aiops.EvidenceWindow，复发过的取这一轮）；信号没读到为 nil
func (m *incidentMatcher) roundOf(inc *aiops.Incident) *incidentRound {
	if r, ok := m.rounds[inc.ID]; ok {
		return r
	}
	var round *incidentRound
	if signals, ok := m.signals(inc.ID); ok {
		start := inc.RoundStartedAt
		if start.IsZero() {
			start = inc.StartedAt
		}
		q := IncidentErrorsQuery{Subject: inc.Subject, Signals: signals}
		for _, sig := range signals {
			q.Members = append(q.Members, sig.EntityKey)
		}
		round = &incidentRound{}
		round.from, _ = aiops.EvidenceWindow(start, time.Time{}, start)
		round.services = newIncidentServices(m.snap, q, round.from)
	}
	m.rounds[inc.ID] = round
	return round
}
