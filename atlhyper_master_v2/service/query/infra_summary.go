package query

import (
	"context"
	"sort"
	"strconv"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// GetInfraSummary 基础设施页顶上四个数与「按命名空间」；集群还没上报时返回 ErrSnapshotNotReady，只是没有节点读数时那几项为空
func (q *OTelQuery) GetInfraSummary(ctx context.Context, clusterID string) (*model.InfraSummary, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	out := infraSummary(snap)
	if out == nil {
		return nil, model.ErrSnapshotNotReady
	}
	return out, nil
}

// infraSummary 各项合计，集群还没上报时为 nil；K8s 自己存的数量都认得出，万一有认不出的那一项不计入合计
func infraSummary(snap *cluster.ClusterSnapshot) *model.InfraSummary {
	readings := nodeReadings(snap)
	usage := nodeUsage(snap, readings)
	if usage == nil {
		return nil
	}
	out := &model.InfraSummary{NodeUsage: *usage, Namespaces: []model.NamespaceUsage{}, NodeMetricsOverdue: snap.OTel != nil && snap.OTel.NodeMetricsOverdue,
		CPUPending: cpuPending(readings)}

	var capCPU, allocCPU, allocMem int64
	addTo := func(total *int64, parse func(string) (int64, bool), quantity string) {
		v, _ := parse(quantity)
		*total += v
	}
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		addTo(&capCPU, model_v3.ParseCPU, n.Capacity.CPU)
		addTo(&out.Capacity.MemoryBytes, model_v3.ParseMemory, n.Capacity.Memory)
		addTo(&allocCPU, model_v3.ParseCPU, n.Allocatable.CPU)
		addTo(&allocMem, model_v3.ParseMemory, n.Allocatable.Memory)
		if pods, err := strconv.Atoi(n.Allocatable.Pods); err == nil {
			out.Pods.Capacity += pods
			out.Pods.PerNodeMax = max(out.Pods.PerNodeMax, pods)
		}
	}
	out.Capacity.CPUCores = round1(float64(capCPU) / 1000)

	var diskTotal, diskUsed int64
	for i := range readings {
		nm := &readings[i]
		if d := nm.PrimaryDiskIndex(); d >= 0 {
			diskTotal += nm.Disks[d].TotalBytes
			diskUsed += nm.Disks[d].TotalBytes - nm.Disks[d].AvailBytes
		}
	}
	out.Capacity.DiskBytes = diskTotal
	if diskTotal > 0 {
		pct := round1(float64(diskUsed) / float64(diskTotal) * 100)
		out.DiskPct = &pct
	}

	type nsAcc struct {
		pods          int
		cpu, mem      int64
		hasCPU, hasMm bool
	}
	byNS := map[string]*nsAcc{}
	var reqCPU, reqMem int64
	out.Pods.Total = len(snap.Pods)
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.IsFinished() {
			out.Pods.Finished++
			continue
		}
		if p.IsRunning() {
			out.Pods.Running++
		} else {
			out.Pods.NotRunning++
		}
		// 申请量按容器之和计（init 容器只在启动时占用，不算进长期申请）
		for _, c := range p.Containers {
			addTo(&reqCPU, model_v3.ParseCPU, c.Requests["cpu"])
			addTo(&reqMem, model_v3.ParseMemory, c.Requests["memory"])
		}
		acc := byNS[p.Summary.Namespace]
		if acc == nil {
			acc = &nsAcc{}
			byNS[p.Summary.Namespace] = acc
		}
		acc.pods++
		if v, ok := model_v3.ParseCPU(p.Status.CPUUsage); ok && p.Status.CPUUsage != "" {
			acc.cpu, acc.hasCPU = acc.cpu+v, true
		}
		if v, ok := model_v3.ParseMemory(p.Status.MemoryUsage); ok && p.Status.MemoryUsage != "" {
			acc.mem, acc.hasMm = acc.mem+v, true
		}
	}
	out.Requested.CPUPct = pctOf(reqCPU, allocCPU)
	out.Requested.MemoryPct = pctOf(reqMem, allocMem)

	for name, acc := range byNS {
		u := model.NamespaceUsage{Name: name, Pods: acc.pods}
		if acc.hasCPU && allocCPU > 0 {
			v := pctOf(acc.cpu, allocCPU)
			u.CPUPct = &v
		}
		if acc.hasMm && allocMem > 0 {
			v := pctOf(acc.mem, allocMem)
			u.MemoryPct = &v
		}
		out.Namespaces = append(out.Namespaces, u)
	}
	sort.Slice(out.Namespaces, func(i, j int) bool {
		a, b := larger(out.Namespaces[i]), larger(out.Namespaces[j])
		if a != b {
			return a > b
		}
		return out.Namespaces[i].Name < out.Namespaces[j].Name
	})
	return out
}

func pctOf(part, whole int64) float64 {
	if whole <= 0 {
		return 0
	}
	return round1(float64(part) / float64(whole) * 100)
}

func larger(u model.NamespaceUsage) float64 {
	v := -1.0
	if u.CPUPct != nil {
		v = *u.CPUPct
	}
	if u.MemoryPct != nil && *u.MemoryPct > v {
		v = *u.MemoryPct
	}
	return v
}
