package alertcond

import (
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/subject"
	"AtlHyper/atlhyper_master_v2/model"
	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
	"AtlHyper/model_v3/slo"
)

// reading 一个对象这一刻的值
type reading struct {
	entityKey string
	kind      string // service / pod / node
	namespace string
	name      string
	value     float64
	// 探测连续失败的读数才有：最近一次没打开（没到门槛也算）、最近几次里最近一次失败的时刻（严格恢复用）
	failing                       bool
	lastFailureAt                 time.Time
	failingSince                  time.Time // 现在这一段连续失败从哪一次开始；不知道为零（ProbeHostStatus.FailingSince）
	host, errorType, certNotAfter string    // 探测的域名；最近一次失败的类别（probe.Error*），打得开为空；证书什么时候到期（RFC 3339）
	recoveredAt                   time.Time // 看连续失败的：最近一次没打开之后第一次打得开的时刻（ProbeHostStatus.RecoveredAt）
	// notNew 这一轮不是新证据（服务统计是同一批请求或沿用的，aiops.ServiceStatsNotNew）：照样显示，不推进计时
	notNew bool
	windowed
}

// readings 快照里条件对象的当前值；没采到的对象不出现（⛔ 不当成 0）
func readings(snap *cluster.ClusterSnapshot, t model.ConditionTarget, metric string) []reading {
	if snap == nil {
		return nil
	}
	switch t.Kind {
	case model.ConditionTargetService:
		return serviceReadings(snap, t, metric)
	case model.ConditionTargetPod:
		return podReadings(snap, t, metric)
	case model.ConditionTargetNode:
		return nodeReadings(snap, t, metric)
	case model.ConditionTargetPVC:
		return pvcReadings(snap, t, metric)
	}
	return nil
}

// pvcReadings 存储卷用量占容量的比例（容量不知道的不算）。挂在 Pod 上的读数落在那个 Pod（按名字排第一个；事件主体随之是它的工作负载，
// 故障链从它画起）；没有 Pod 挂着的落在 PVC 自身
func pvcReadings(snap *cluster.ClusterSnapshot, t model.ConditionTarget, metric string) []reading {
	if metric != "pvc.usage_pct" || snap.OTel == nil {
		return nil
	}
	var mountedBy map[string]string // PVC → 挂着它的 Pod（同一命名空间）
	var out []reading
	wholeDisk, seen := snap.WholeDiskVolumes(), map[string]bool{}
	for _, v := range snap.OTel.VolumesNow {
		if v.Namespace != t.Namespace || (t.Name != "" && v.PVC != t.Name) || v.CapacityBytes <= 0 {
			continue
		}
		if node, ok := wholeDisk[v.Namespace+"/"+v.PVC]; ok && t.Name == "" {
			disk := fmt.Sprint(node, "/", v.CapacityBytes)
			if seen[disk] {
				continue // 报的是整块盘的用量，同一块盘上的前一个已经说了
			}
			seen[disk] = true
		}
		if mountedBy == nil {
			mountedBy = podsMountingPVCs(snap, t.Namespace)
		}
		r := reading{entityKey: aiops.EntityKey(v.Namespace, "pvc", v.PVC), kind: "pvc", namespace: v.Namespace, name: v.PVC,
			value: float64(v.UsedBytes) / float64(v.CapacityBytes) * 100}
		if pod := mountedBy[v.PVC]; pod != "" {
			r.entityKey, r.kind, r.name = aiops.EntityKey(v.Namespace, "pod", pod), "pod", pod
		}
		out = append(out, r)
	}
	return out
}

// podsMountingPVCs 命名空间里各 PVC 由哪个 Pod 挂着（几个 Pod 挂同一个时取名字排第一的，结果稳定）
func podsMountingPVCs(snap *cluster.ClusterSnapshot, namespace string) map[string]string {
	out := map[string]string{}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Namespace != namespace {
			continue
		}
		for _, vol := range p.Volumes {
			if vol.Type != "PVC" || vol.Source == "" {
				continue
			}
			if cur, ok := out[vol.Source]; !ok || p.Summary.Name < cur {
				out[vol.Source] = p.Summary.Name
			}
		}
	}
	return out
}

func serviceReadings(snap *cluster.ClusterSnapshot, t model.ConditionTarget, metric string) []reading {
	if snap.OTel == nil {
		return nil
	}
	var out []reading
	for _, s := range snap.OTel.APMServices {
		if !aiops.ServiceNamespaceMatches(t.Namespace, s.Namespace) || s.Name != t.Name || !t.MatchesEnv(s.Environment) {
			continue
		}
		if r, ok := serviceReading(s, snap.OTel.APMServicesAt, metric); ok { // 目标不带环境 = 各环境都算，每个环境一个读数
			r.notNew = aiops.ServiceStatsNotNew(snap.OTel, s)
			out = append(out, r)
		}
	}
	if len(out) == 0 && metric == "service.rps" {
		// 服务列表只含最近 15 分钟有请求的服务：流量全停后它会从列表消失。最近一小时的服务曲线里还有它，
		// 说明是没有请求了，请求量按 0 算（否则「请求量低于 N」恰在流量归零时没有读数、计时断开）；曲线按环境分，各环境一个
		for _, at := range recentEnvs(snap.OTel.APMTimeSeries, t.Namespace, t.Name) {
			if !t.MatchesEnv(at.env) {
				continue
			}
			out = append(out, reading{entityKey: aiops.ServiceKey(at.namespace, t.Name, at.env), kind: "service", namespace: at.namespace, name: t.Name})
		}
	}
	return out
}

// serviceMetric 服务指标的读数（实时的服务列表与回放的服务曲线共用）：错误率、P95 只在有请求时有读数
// （没有请求时无从说起）；请求量总有读数
func serviceMetric(metric string, rps, successRate, p95Ms float64) (float64, bool) {
	switch metric {
	case "service.error_rate":
		return (1 - successRate) * 100, rps > 0
	case "service.p95":
		return p95Ms, rps > 0
	case "service.rps":
		return rps, true
	}
	return 0, false
}

// envAt 一个服务曲线的（命名空间，环境）
type envAt struct{ namespace, env string }

// recentEnvs 这个服务在最近一小时的服务曲线里有数据的（命名空间，环境）（一小时内出现在服务列表里过；命名空间按 ServiceNamespaceMatches 认）
func recentEnvs(series []cluster.APMServiceTimeSeries, namespace, name string) []envAt {
	var out []envAt
	for _, s := range series {
		at := envAt{s.Namespace, s.Environment}
		if aiops.ServiceNamespaceMatches(namespace, s.Namespace) && s.ServiceName == name && len(s.Points) > 0 && !slices.Contains(out, at) {
			out = append(out, at)
		}
	}
	return out
}

// podReadings 用量占上限的比例：每个容器都设了上限、且有用量时才算（缺一个上限、或有一个认不出，总上限就不是真的上限）
func podReadings(snap *cluster.ClusterSnapshot, t model.ConditionTarget, metric string) []reading {
	var subjects map[string]string
	if t.Name != "" {
		subjects = subject.ResolveSubjects(snap)
	}
	resource, parse := "memory", modelv3.ParseMemory
	usageOf := func(p *cluster.Pod) string { return p.Status.MemoryUsage }
	if metric == "pod.cpu_limit_pct" {
		resource, parse = "cpu", modelv3.ParseCPU
		usageOf = func(p *cluster.Pod) string { return p.Status.CPUUsage }
	} else if metric != "pod.memory_limit_pct" {
		return nil
	}
	var out []reading
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Namespace != t.Namespace {
			continue
		}
		key := aiops.EntityKey(p.Summary.Namespace, "pod", p.Summary.Name)
		if t.Name != "" {
			_, typ, name := aiops.SplitEntityKey(subjects[key])
			if typ == "pod" || name != t.Name {
				continue
			}
		}
		used, ok := parse(usageOf(p))
		if !ok || usageOf(p) == "" || len(p.Containers) == 0 {
			continue
		}
		var limit int64
		complete := true
		for _, c := range p.Containers {
			l, ok := parse(c.Limits[resource])
			if !ok || l <= 0 {
				complete = false
				break
			}
			limit += l
		}
		if !complete {
			continue
		}
		out = append(out, reading{entityKey: key, kind: "pod", namespace: p.Summary.Namespace, name: p.Summary.Name,
			value: float64(used) / float64(limit) * 100})
	}
	return out
}

func nodeReadings(snap *cluster.ClusterSnapshot, t model.ConditionTarget, metric string) []reading {
	if snap.OTel == nil {
		return nil
	}
	var out []reading
	for i := range snap.OTel.MetricsNodes {
		n := &snap.OTel.MetricsNodes[i]
		if t.Name != "" && n.NodeName != t.Name {
			continue
		}
		v, ok := nodeValue(n, metric)
		if !ok {
			continue
		}
		out = append(out, reading{entityKey: aiops.EntityKey(aiops.ClusterScope, "node", n.NodeName), kind: "node", name: n.NodeName, value: v})
	}
	return out
}

func nodeValue(n *metrics.NodeMetrics, metric string) (float64, bool) {
	missing := func(section string) bool { return slices.Contains(n.Unavailable, section) }
	switch metric {
	case "node.cpu":
		return n.CPU.UsagePct, n.HasRates(metrics.SectionCPU)
	case "node.memory":
		return n.Memory.UsagePct, !missing(metrics.SectionMemory)
	case "node.disk":
		// 已挂载分区里最满的（回放取同一批分区）；没有挂载点的块设备只有读写计数、没有用量，不参与
		if missing(metrics.SectionDisks) {
			return 0, false
		}
		top, seen := 0.0, false
		for _, d := range n.Disks {
			if d.MountPoint != "" {
				top, seen = max(top, d.UsagePct), true
			}
		}
		return top, seen
	case "node.temperature":
		// 没有任何温度传感器时，0 是「没采到」而不是 0 ℃
		if missing(metrics.SectionTemperature) || (n.Temperature.CPUTempC == 0 && len(n.Temperature.Sensors) == 0) {
			return 0, false
		}
		return n.Temperature.CPUTempC, true
	}
	return 0, false
}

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

// verdict 一组读数对线的判断
type verdict struct {
	worst      reading   // 最过线（或离线最近）的那个
	has        bool      // 有没有读数
	breached   []reading // 过线的对象（最过线的在前）
	subjectKey string    // 事件的主体：最过线的对象所属的工作负载（Pod），或对象自身
	matched    int       // 看到几个对象
	// noNewEvidence 有读数、但都不是这一轮的新证据（服务统计是同一批请求或沿用的）：这一轮暂停
	noNewEvidence bool
	calmed        bool // 过着线、可是眼下已经回到线内（calmedDown）
}

func judge(op string, threshold float64, rs []reading) verdict {
	v := verdict{noNewEvidence: len(rs) > 0}
	for _, r := range rs {
		v.noNewEvidence = v.noNewEvidence && r.notNew
		if !v.has || worse(op, r.value, v.worst.value) {
			v.worst, v.has = r, true
		}
		if model.ConditionBreached(op, r.value, threshold) {
			v.breached = append(v.breached, r)
		}
	}
	v.calmed = calmedDown(op, threshold, v.breached)
	slices.SortFunc(v.breached, func(a, b reading) int {
		if worse(op, a.value, b.value) {
			return -1
		}
		if worse(op, b.value, a.value) {
			return 1
		}
		return 0
	})
	return v
}

// worse a 比 b 更靠近 / 更过线
func worse(op string, a, b float64) bool {
	if op == model.ConditionOpBelow {
		return a < b
	}
	return a > b
}
