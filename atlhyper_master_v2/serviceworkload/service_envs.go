package serviceworkload

import (
	"sort"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// envKey 一个集群里一个服务落在一个 K8s 命名空间（数据没带 K8s 命名空间时为空串）
type envKey struct{ cluster, namespace, name, k8sNamespace string }

// envSeen 这个落点最近一次见到的环境
type envSeen struct {
	env      string
	lastSeen time.Time
}

// rememberEnvs 记下这一轮服务清单与每分钟曲线里见到的（命名空间，服务名，环境），7 天没见过的忘掉；
// 同一个落点只留最近一次见到的环境（应用开始报环境、或改了环境名时，旧的不再算）。只在内存里：主控重启后从头记。调用方持锁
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
			m.envs[k] = envSeen{env: env, lastSeen: at}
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
