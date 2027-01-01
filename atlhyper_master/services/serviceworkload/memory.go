package serviceworkload

import (
	"sort"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

var log = logger.Module("ServiceWorkload")

const (
	// forgetAfter Deployment 连续这么久不在快照里才忘（Argo 删了重建的那一下不算）
	forgetAfter = 10 * time.Minute
	// persistStep 最近一次见到、确认的时刻往后挪不到这么多时不写库（快照每 10 秒一份，没必要每份都写）
	persistStep = time.Hour
	// abandonAfter 这么久没确认过的行删掉：集群不再上报时，它的行不会一直留着
	abandonAfter = 30 * 24 * time.Hour
	// deploymentsKind 快照 StaleKinds 里 Deployment 这一类的名字
	deploymentsKind = "deployments"
)

// rowKey 一个集群里的一个链路服务（命名空间，服务名，环境）
type rowKey struct{ cluster, namespace, service, env string }

// entry 记下的一条对应
type entry struct {
	deployment string
	// k8sNamespace Deployment 所在的 K8s 命名空间；空串 = 按服务的命名空间认（旧版 Agent、加这一列之前记下的）
	k8sNamespace string
	lastSeen     time.Time
	confirmedAt  time.Time
	// stored 库里的那一行；nil = 还没写过
	stored *database.TracedServiceWorkload
	// missingSince Deployment 从什么时候起不在快照里；在时为零值（只在内存里，重启后从头计）
	missingSince time.Time
}

func (e *entry) row(k rowKey) database.TracedServiceWorkload {
	return database.TracedServiceWorkload{
		ClusterID: k.cluster, Namespace: k.namespace, Service: k.service, Environment: k.env, K8sNamespace: e.k8sNamespace,
		Deployment: e.deployment, LastSeen: e.lastSeen, ConfirmedAt: e.confirmedAt,
	}
}

// placement Deployment 在快照里的键「K8s 命名空间/名字」
func (e *entry) placement(k rowKey) string {
	ns := e.k8sNamespace
	if ns == "" {
		ns = k.namespace
	}
	return ns + "/" + e.deployment
}

// needsWrite 和库里的那一行比，有没有值得写的变化
func (e *entry) needsWrite() bool {
	s := e.stored
	return s == nil || s.Deployment != e.deployment || s.K8sNamespace != e.k8sNamespace ||
		e.lastSeen.Sub(s.LastSeen) >= persistStep || e.confirmedAt.Sub(s.ConfirmedAt) >= persistStep
}

type memory struct {
	repo database.TracedServiceWorkloadRepository
	now  func() time.Time

	mu      sync.Mutex
	entries map[rowKey]*entry
	removed map[rowKey]struct{} // 已忘、库里还没删的
	// envs 见过的服务环境（service_envs.go）：启动时从库里读回，这一轮的判断只读内存
	envs map[envKey]envSeen
	// purgedAt 上一次按「很久没确认」清库的时刻
	purgedAt time.Time

	stop chan struct{}
	done chan struct{}
}

func newMemory(repo database.TracedServiceWorkloadRepository) *memory {
	return &memory{
		repo:    repo,
		now:     time.Now,
		entries: map[rowKey]*entry{},
		removed: map[rowKey]struct{}{},
	}
}

// EnrichSnapshot 见 Memory
func (m *memory) EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot) {
	now := m.now().UTC()
	present, judged := deploymentsOf(snap)

	m.mu.Lock()
	defer m.mu.Unlock()

	var learned []string
	if snap.OTel != nil && judged {
		for _, w := range snap.OTel.ServiceWorkloads {
			if m.learn(rowKey{clusterID, w.Namespace, w.Service, w.Environment}, w.Workload, w.K8sNamespace, w.LastSeen.UTC(), present, now) {
				learned = append(learned, w.Namespace+"/"+w.Service+"@"+w.Environment+"→"+w.K8sNamespace+"/"+w.Workload)
			}
		}
		// 旧版 Agent 不带 ServiceWorkloads：服务列表里标了 Deployment 的就是这一刻见到的
		for _, a := range snap.OTel.APMServices {
			if m.learn(rowKey{clusterID, a.Namespace, a.Name, a.Environment}, a.Workload, a.K8sNamespace, now, present, now) {
				learned = append(learned, a.Namespace+"/"+a.Name+"@"+a.Environment+"→"+a.K8sNamespace+"/"+a.Workload)
			}
		}
	}
	forgotten := m.checkPresence(clusterID, present, judged, now)
	if len(learned) > 0 {
		sort.Strings(learned)
		log.Info("记下链路服务名与 Deployment 的对应", "cluster", clusterID, "count", len(learned), "rows", strings.Join(learned, ", "))
	}
	if len(forgotten) > 0 {
		sort.Strings(forgotten)
		log.Info("Deployment 已不在，忘掉服务名对应", "cluster", clusterID, "count", len(forgotten), "rows", strings.Join(forgotten, ", "))
	}
	if snap.OTel != nil {
		snap.OTel.ServiceWorkloads = m.merged(clusterID, snap.OTel.ServiceWorkloads, present, judged)
		snap.OTel.KnownServiceEnvs = m.rememberEnvs(clusterID, snap.OTel, now)
	}
}

// learn 合进一条对应：只记 Deployment 此刻在快照里（它的 K8s 命名空间里）的；已有时按最近一次见到取晚的（相等时取这次带来的）。
// 带环境的一条记下时，同一个服务不带环境、落在同一个 Deployment 的旧行（应用开始报环境之前记下的）忘掉。返回是不是新记下的
func (m *memory) learn(k rowKey, deployment, k8sNamespace string, lastSeen time.Time, present map[string]bool, now time.Time) bool {
	cand := &entry{deployment: deployment, k8sNamespace: k8sNamespace}
	if k.service == "" || deployment == "" || !present[cand.placement(k)] {
		return false
	}
	if k.env != "" {
		legacy := rowKey{k.cluster, k.namespace, k.service, ""}
		if old := m.entries[legacy]; old != nil && old.placement(legacy) == cand.placement(k) {
			delete(m.entries, legacy)
			m.removed[legacy] = struct{}{}
		}
	}
	e := m.entries[k]
	if e == nil {
		m.entries[k] = &entry{deployment: deployment, k8sNamespace: k8sNamespace, lastSeen: lastSeen, confirmedAt: now}
		delete(m.removed, k)
		return true
	}
	if lastSeen.After(e.lastSeen) || lastSeen.Equal(e.lastSeen) && (deployment != e.deployment || k8sNamespace != e.k8sNamespace) {
		e.deployment, e.k8sNamespace, e.lastSeen = deployment, k8sNamespace, lastSeen
	}
	return false
}

// checkPresence 这个集群记下的对应，Deployment 还在不在：在的记确认时刻；连续 forgetAfter 不在的忘掉。
// 这份快照的 Deployment 没采到（沿用旧数据或留空）时不判。返回忘掉的
func (m *memory) checkPresence(clusterID string, present map[string]bool, judged bool, now time.Time) []string {
	if !judged {
		return nil
	}
	var forgotten []string
	for k, e := range m.entries {
		if k.cluster != clusterID {
			continue
		}
		if present[e.placement(k)] {
			e.missingSince, e.confirmedAt = time.Time{}, now
			continue
		}
		if e.missingSince.IsZero() {
			e.missingSince = now
		}
		if now.Sub(e.missingSince) >= forgetAfter {
			delete(m.entries, k)
			m.removed[k] = struct{}{}
			forgotten = append(forgotten, k.namespace+"/"+k.service+"@"+k.env+"→"+e.placement(k))
		}
	}
	return forgotten
}

// merged 快照里的对应：Agent 带的，加上记下的；同一个服务名取最近一次见到较晚的（相等取 Agent 的）。
// 记下的只补 Deployment 还在的（这一轮 Deployment 没采到时不知道，照补）。按命名空间、服务名排序
func (m *memory) merged(clusterID string, agent []apm.ServiceWorkload, present map[string]bool, judged bool) []apm.ServiceWorkload {
	byKey := make(map[rowKey]apm.ServiceWorkload, len(agent))
	for _, w := range agent {
		byKey[rowKey{clusterID, w.Namespace, w.Service, w.Environment}] = w
	}
	for k, e := range m.entries {
		if k.cluster != clusterID || judged && !present[e.placement(k)] {
			continue
		}
		if cur, ok := byKey[k]; ok && !e.lastSeen.After(cur.LastSeen) {
			continue
		}
		byKey[k] = apm.ServiceWorkload{Namespace: k.namespace, Service: k.service, Environment: k.env, K8sNamespace: e.k8sNamespace, Workload: e.deployment, LastSeen: e.lastSeen}
	}
	if len(byKey) == 0 {
		return agent
	}
	out := make([]apm.ServiceWorkload, 0, len(byKey))
	for _, w := range byKey {
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		if out[i].Service != out[j].Service {
			return out[i].Service < out[j].Service
		}
		return out[i].Environment < out[j].Environment
	})
	return out
}

// deploymentsOf 快照里的 Deployment（「命名空间/名字」）；judged = 这一轮 Deployment 真采到了（不在 StaleKinds 里）
func deploymentsOf(snap *cluster.ClusterSnapshot) (present map[string]bool, judged bool) {
	for _, k := range snap.StaleKinds {
		if k.Kind == deploymentsKind {
			return nil, false
		}
	}
	present = make(map[string]bool, len(snap.Deployments))
	for i := range snap.Deployments {
		d := &snap.Deployments[i].Summary
		present[d.Namespace+"/"+d.Name] = true
	}
	return present, true
}
