package serviceworkload

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// envKey 一个集群里一个服务落在一个 K8s 命名空间（数据没带 K8s 命名空间时为空串）
type envKey struct{ cluster, namespace, name, k8sNamespace string }

// envSeen 这个落点最近一次见到的环境
type envSeen struct {
	env      string
	lastSeen time.Time
	// stored 库里记的那一份；nil = 还没写过
	stored *envSeen
}

// rememberEnvs 记下这一轮服务清单与每分钟曲线里见到的（命名空间，服务名，环境），7 天没见过的忘掉；
// 同一个落点只留最近一次见到的环境（应用开始报环境、或改了环境名时，旧的不再算）。这一轮只读内存，
// 写库由 flush 按 persistStep 节流（主控重启后从库里读回，见 loadKnownEnvs）。调用方持锁
func (m *memory) rememberEnvs(clusterID string, otel *cluster.OTelSnapshot, now time.Time) []apm.KnownServiceEnv {
	if m.envs == nil {
		m.envs = map[envKey]envSeen{}
	}
	see := func(ns, name, env, k8sNs string, at time.Time) {
		if name == "" {
			return
		}
		k := envKey{clusterID, ns, name, k8sNs}
		if cur, ok := m.envs[k]; !ok || !at.Before(cur.lastSeen) {
			m.envs[k] = envSeen{env: env, lastSeen: at, stored: cur.stored}
		}
	}
	for i := range otel.APMServices {
		a := &otel.APMServices[i]
		see(a.Namespace, a.Name, a.Environment, a.K8sNamespace, now)
	}
	for i := range otel.APMTimeSeries {
		ts := &otel.APMTimeSeries[i]
		if n := len(ts.Points); n > 0 && !m.hasPlacement(clusterID, ts.Namespace, ts.ServiceName) {
			see(ts.Namespace, ts.ServiceName, ts.Environment, "", ts.Points[n-1].Timestamp.UTC())
		}
	}
	var out []apm.KnownServiceEnv
	for k, e := range m.envs {
		if k.cluster != clusterID {
			continue
		}
		if now.Sub(e.lastSeen) > apm.ServiceWorkloadWindow {
			delete(m.envs, k)
			continue
		}
		out = append(out, apm.KnownServiceEnv{Namespace: k.namespace, Name: k.name, Environment: e.env, K8sNamespace: k.k8sNamespace, LastSeen: e.lastSeen})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.K8sNamespace < b.K8sNamespace
	})
	return out
}

// hasPlacement 这个服务记过带 K8s 命名空间的落点（有了就不再按每分钟曲线另记一份不带落点的）
func (m *memory) hasPlacement(clusterID, ns, name string) bool {
	for k := range m.envs {
		if k.cluster == clusterID && k.namespace == ns && k.name == name && k.k8sNamespace != "" {
			return true
		}
	}
	return false
}

// loadKnownEnvs 启动时从库里读回见过的服务环境（7 天内的）；读失败时从空的开始（与以前只在内存里一样）
func (m *memory) loadKnownEnvs(ctx context.Context) {
	rows, err := m.repo.ListKnownEnvs(ctx)
	if err != nil {
		log.Error("读回见过的服务环境失败，从空的开始", "err", err)
		return
	}
	now := m.now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.envs == nil {
		m.envs = map[envKey]envSeen{}
	}
	n := 0
	for _, r := range rows {
		if now.Sub(r.LastSeen) > apm.ServiceWorkloadWindow {
			continue
		}
		k := envKey{r.ClusterID, r.Namespace, r.Service, r.K8sNamespace}
		if cur, ok := m.envs[k]; ok && cur.lastSeen.After(r.LastSeen) {
			continue
		}
		stored := envSeen{env: r.Environment, lastSeen: r.LastSeen.UTC()}
		m.envs[k] = envSeen{env: stored.env, lastSeen: stored.lastSeen, stored: &stored}
		n++
	}
	log.Info("已读回见过的服务环境", "rows", n)
}

// knownEnvsToWrite 和库里那份比有变化的（环境变了、还没写过、最近一次见到往后挪了 persistStep 以上）。调用方持锁
func (m *memory) knownEnvsToWrite() []database.KnownServiceEnv {
	var out []database.KnownServiceEnv
	for k, e := range m.envs {
		if s := e.stored; s != nil && s.env == e.env && e.lastSeen.Sub(s.lastSeen) < persistStep {
			continue
		}
		out = append(out, database.KnownServiceEnv{ClusterID: k.cluster, Namespace: k.namespace, Service: k.name, K8sNamespace: k.k8sNamespace,
			Environment: e.env, LastSeen: e.lastSeen})
	}
	return out
}

// markKnownEnvsWritten 记下写进库的那一份。调用方持锁
func (m *memory) markKnownEnvsWritten(rows []database.KnownServiceEnv) {
	for _, r := range rows {
		k := envKey{r.ClusterID, r.Namespace, r.Service, r.K8sNamespace}
		if e, ok := m.envs[k]; ok {
			stored := envSeen{env: r.Environment, lastSeen: r.LastSeen}
			e.stored = &stored
			m.envs[k] = e
		}
	}
}
