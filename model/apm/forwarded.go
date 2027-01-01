// forwarded.go 应用的数据经客户自己的采集器转来、又没带 Pod 信息时，只能按连过来的 Pod 认，会全记到那个采集器头上。
// 入库前按镜像名与标签认得出的已经拿掉了；认不出的在这里再拦一道：一个工作负载不会同时是好几个服务。

package apm

// forwardsAtLeast 同一个工作负载送来这么多个不同的服务，就是转发的。两个不算：应用旁边带一个代理容器、各报各的名字很常见
const forwardsAtLeast = 3

// place 数据标着的落点
type place struct{ namespace, workload string }

// forwarding 哪几个落点其实是转发的
type forwarding map[place]map[string]bool

func (f forwarding) note(at place, service string) {
	if at.workload == "" {
		return
	}
	if f[at] == nil {
		f[at] = map[string]bool{}
	}
	f[at][service] = true
}

func (f forwarding) covers(at place) bool { return len(f[at]) >= forwardsAtLeast }

func placeOf(s *APMService) place {
	if s.WorkloadName != "" {
		return place{s.K8sNamespace, s.WorkloadKind + WorkloadRefSep + s.WorkloadName}
	}
	return place{s.K8sNamespace, s.Pod}
}

// DropForwardedPlaces 拿掉记在转发的那个工作负载上的落点（就地改），宁可空着：主控会按名字再认
func DropForwardedPlaces(rows []APMService) {
	seen := forwarding{}
	for i := range rows {
		seen.note(placeOf(&rows[i]), rows[i].Name)
	}
	for i := range rows {
		if s := &rows[i]; seen.covers(placeOf(s)) {
			s.Workload, s.K8sNamespace, s.WorkloadKind, s.WorkloadName, s.Pod = "", "", "", "", ""
		}
	}
}

// WithoutForwarded 最近见过的「服务 → Deployment」里去掉其实是转发的
func WithoutForwarded(rows []ServiceWorkload) []ServiceWorkload {
	seen := forwarding{}
	for _, w := range rows {
		seen.note(place{w.PlacementNamespace(), w.Workload}, w.Service)
	}
	var out []ServiceWorkload
	for _, w := range rows {
		if !seen.covers(place{w.PlacementNamespace(), w.Workload}) {
			out = append(out, w)
		}
	}
	return out
}
