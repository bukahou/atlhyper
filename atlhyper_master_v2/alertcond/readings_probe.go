package alertcond

// readings_probe.go 域名探测的读数

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// probeReadings 从外面探测：这个域名有探测结果时的连续失败次数、证书剩余天数（证书没读到时没有）。
// 读数落在域名背后第一个服务的入口上（与故障链的入口一环、外部一环对得上）；路由里没有这个域名时落在域名自身
func probeReadings(statuses []model.ProbeHostStatus, snap *cluster.ClusterSnapshot, t model.ConditionTarget, metric string) []reading {
	for _, st := range statuses {
		if st.Host != t.Name || !st.Known {
			continue
		}
		var v float64
		switch metric {
		case "probe.consecutive_failures":
			v = float64(st.ConsecutiveFailures)
		case "probe.cert_days_left":
			if !st.CertKnown {
				return nil
			}
			v = float64(st.CertDaysLeft)
		default:
			return nil
		}
		r := reading{entityKey: aiops.EntityKey("", "external", st.Host), kind: "external", name: st.Host, value: v, host: st.Host}
		if metric == "probe.consecutive_failures" {
			r.failing, r.lastFailureAt, r.recoveredAt = st.ConsecutiveFailures > 0, st.LastFailureAt, st.RecoveredAt
			r.failingSince = st.FailingSince
		}
		if backends := hostBackends(snap, st.Host); len(backends) > 0 {
			ns, svc := slo.SplitServiceKey(backends[0])
			r.entityKey, r.kind, r.namespace, r.name = aiops.IngressEntityKey(backends[0]), "ingress", ns, svc
		}
		return []reading{r}
	}
	return nil
}

// hostBackends 域名背后的服务（namespace/service，已排序）；没有快照或路由里没有这个域名时为空
func hostBackends(snap *cluster.ClusterSnapshot, host string) []string {
	if snap == nil {
		return nil
	}
	for _, r := range snap.EntryRoutes() {
		if r.Host == host {
			return r.Backends
		}
	}
	return nil
}
