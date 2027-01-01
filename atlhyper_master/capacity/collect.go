// collect.go 从指标与快照里收集预测要用的数：每天的用量、各块盘、Pod 名额、申请的内存。

package capacity

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/kube"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// collectDaily 节点内存、各块盘与 PVC 的每天最大值 → 各自一项；known 是这个集群已经存着的各块盘
func collectDaily(fresh map[string]freshEntry, daily *metrics.CapacityDaily, known []model.CapacityForecast) {
	collectDisks(fresh, daily.Disks, known)
	for _, n := range daily.Nodes {
		if _, outside := machine.NameOfHost(n.Node); outside {
			continue
		}
		key := model.CapacityKindNodeMemory + ":" + n.Node
		e := fresh[key]
		e.item = model.CapacityForecast{Key: key, Kind: model.CapacityKindNodeMemory, Subject: model.CapacitySubject{Name: n.Node},
			CapacityBytes: n.TotalBytes, UsedBytes: int64(n.MaxPct / 100 * float64(n.TotalBytes))}
		e.points = append(e.points, model.CapacityPoint{Day: n.Day, Value: round1(n.MaxPct)})
		fresh[key] = e
	}
	for _, v := range daily.Volumes {
		if v.CapacityBytes <= 0 {
			continue
		}
		key := model.CapacityKindVolume + ":" + v.Namespace + ":" + v.PVC
		e := fresh[key]
		e.item = model.CapacityForecast{Key: key, Kind: model.CapacityKindVolume, Subject: model.CapacitySubject{Namespace: v.Namespace, Name: v.PVC},
			CapacityBytes: v.CapacityBytes, UsedBytes: v.MaxUsedBytes}
		e.points = append(e.points, model.CapacityPoint{Day: v.Day, Value: round1(float64(v.MaxUsedBytes) / float64(v.CapacityBytes) * 100)})
		fresh[key] = e
	}
}

// podSlotsToday 集群按内存的申请量还能放多少：没结束的 Pod 申请的内存合计 ÷ 所有节点可分配的内存
func podSlotsToday(snap *cluster.ClusterSnapshot, today time.Time) (freshEntry, bool) {
	requested, allocatable, known := memoryRequested(snap)
	if !known || allocatable <= 0 {
		return freshEntry{}, false
	}
	key := model.CapacityKindPodSlots
	pct := round1(float64(requested) / float64(allocatable) * 100)
	return freshEntry{
		item:   model.CapacityForecast{Key: key, Kind: model.CapacityKindPodSlots, CapacityBytes: allocatable, UsedBytes: requested},
		points: []model.CapacityPoint{{Day: today.Format(dayLayout), Value: pct}},
	}, true
}

// memoryRequested 全部没结束的 Pod 申请的内存与各节点可分配的内存；有一项的写法认不出时合计不知道（known 为 false）
func memoryRequested(snap *cluster.ClusterSnapshot) (requested, allocatable int64, known bool) {
	if snap == nil {
		return 0, 0, true
	}
	known = true
	add := func(total *int64, quantity string) {
		v, ok := kube.ParseMemory(quantity)
		*total, known = *total+v, known && ok
	}
	for i := range snap.Nodes {
		add(&allocatable, snap.Nodes[i].Allocatable.Memory)
	}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.IsFinished() {
			continue
		}
		for _, c := range p.Containers {
			add(&requested, c.Requests["memory"])
		}
	}
	return requested, allocatable, known
}

// planable 方案目前能改的对象
func planable(kind string) bool { return slices.Contains(model.PlanTargetKinds, kind) }

func (s *Service) query(ctx context.Context, clusterID, sub string, since time.Duration, out any) error {
	params := command.QueryMetricsParams{SubAction: sub, Since: since.String()}
	if err := params.Validate(); err != nil {
		return err
	}
	res, err := s.cmds.ExecuteCommandSync(ctx, &model.CreateCommandRequest{ClusterID: clusterID, Action: command.ActionQueryMetrics,
		Source: command.SourceWeb, Params: params.ToParams()}, s.cfg.CmdTimeout)
	if err != nil {
		return err
	}
	if !res.Success {
		return fmt.Errorf("Station 查询失败: %s", res.Error)
	}
	return json.Unmarshal([]byte(res.Output), out)
}
