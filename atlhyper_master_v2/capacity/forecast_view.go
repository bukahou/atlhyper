// forecast_view.go 读容量预测：列表与单个对象的详情，补上现在的用量。

package capacity

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/memoryfill"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// ==================== 读 ====================

// Forecasts 见 Capacity
func (s *Service) Forecasts(ctx context.Context, clusterID string) (*model.CapacityForecastList, error) {
	rows, err := s.repo.List(ctx, clusterID, kindForecast)
	if err != nil {
		return nil, err
	}
	out := &model.CapacityForecastList{Items: []model.CapacityForecast{}, Params: s.cfg.Params,
		Summary: model.CapacitySummary{UnderRequested: model.CapacityUnderRequested{Items: []model.CapacityListedWorkload{}}}, NearLimit: s.nearLimit(clusterID)}
	var latest time.Time
	snap, _ := s.snaps.GetSnapshot(clusterID)
	for _, r := range rows {
		var d model.CapacityForecastDetail
		if err := json.Unmarshal([]byte(r.ResultJSON), &d); err != nil {
			return nil, fmt.Errorf("解析预测 %s: %w", r.Key, err)
		}
		if !s.listed(clusterID, d.Item) {
			continue
		}
		d = s.withLive(d, snap)
		out.Items = append(out.Items, d.Item)
		out.DataDays = max(out.DataDays, d.Item.Days)
		if r.ComputedAt.After(latest) {
			latest = r.ComputedAt
		}
		if d.Item.Kind == model.CapacityKindPodSlots {
			pct := d.Item.NowPct
			out.Summary.RequestedPct = &pct
			out.Summary.RequestedBytes, out.Summary.AllocatableBytes = d.Item.UsedBytes, d.Item.CapacityBytes
		}
	}
	out.Items = foldWholeDiskVolumes(out.Items, snap)
	sortForecasts(out.Items)
	out.Summary.First = model.FirstToRunOut(out.Items)
	if !latest.IsZero() {
		out.ComputedAt = latest.UTC().Format(time.RFC3339)
	}

	rs, err := s.loadRightsizingRecord(ctx, clusterID) // 合计是上一次计算的读数，与表里的判断同一次；建议失效不影响它
	if err != nil {
		return nil, err
	}
	// 列出的都是有实际用量、判过的（合适的与数据不够的不列）
	out.Summary.Compared, out.Summary.TooShort = rs.Rest.Fine+len(rs.Items), rs.Rest.TooShort
	var under []model.CapacityWorkload
	for _, it := range rs.Items {
		if sg := it.Suggestion; sg != nil && sg.Code == model.SuggestLowerRequest && sg.Resource == resourceMemory {
			out.Summary.OverRequested.Bytes += int64(sg.Savings)
			out.Summary.OverRequested.Services++
		}
		if it.Verdict == model.RightsizeTight || it.Verdict == model.RightsizeUnder {
			under = append(under, it.Workload)
		}
	}
	out.Summary.UnderRequested.Count = len(under)
	out.Summary.UnderRequested.Items = model.ListedWorkloads(under)[:min(underNamed, len(under))]
	return out, nil
}

// nearLimit 内存一直贴着上限的容器，只列最要紧的几个
func (s *Service) nearLimit(clusterID string) model.CapacityNearLimit {
	out := model.CapacityNearLimit{Items: []aiops.MemoryNearLimit{}, Percent: memoryfill.NearLimitPercent, Hours: int(memoryfill.NearLimitAfter / time.Hour)}
	if s.near == nil {
		return out
	}
	all := s.near.MemoryNearLimit(clusterID)
	out.Items, out.Total = append(out.Items, all[:min(model.CapacityNearLimitShown, len(all))]...), len(all)
	return out
}

// underNamed 「申请不够的」点名几个（最要紧的在前）；其余看 rightsizing 表
const underNamed = 2

// ForecastDetail 见 Capacity
func (s *Service) ForecastDetail(ctx context.Context, clusterID, key string) (*model.CapacityForecastDetail, error) {
	r, err := s.repo.Get(ctx, clusterID, kindForecast, key)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, model.ErrCapacityNotFound
	}
	var d model.CapacityForecastDetail
	if err := json.Unmarshal([]byte(r.ResultJSON), &d); err != nil {
		return nil, fmt.Errorf("解析预测 %s: %w", key, err)
	}
	snap, _ := s.snaps.GetSnapshot(clusterID)
	d = s.withLive(d, snap)
	return &d, nil
}

// withLive 读的时候按存下的每天最大值与现在的实时读数现算一遍（「现在」、跳变、多久用满、往后推的曲线），
// 不停在上次重算的值；每天的最大值仍是定时重算时取的，上次算的时刻照旧
func (s *Service) withLive(d model.CapacityForecastDetail, snap *cluster.ClusterSnapshot) model.CapacityForecastDetail {
	now := s.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	out := forecastOf(d.Item, d.History, today, s.cfg.Params, liveOf(snap, d.Item))
	out.ComputedAt = d.ComputedAt
	return out
}

// liveOf 一项的实时读数：节点的内存与系统盘取指标快照里同一个节点（系统盘按同一个挂载点，与节点页同一块），
// 存储卷取 kubelet 统计（VolumesNow），集群申请量取 K8s 快照。没有快照、这一节没采到、对象不在、有一项数量认不出时为 nil
func liveOf(snap *cluster.ClusterSnapshot, item model.CapacityForecast) *liveReading {
	if snap == nil {
		return nil
	}
	if item.Kind == model.CapacityKindPodSlots {
		requested, allocatable, known := memoryRequested(snap)
		if !known || allocatable <= 0 {
			return nil
		}
		return &liveReading{pct: float64(requested) / float64(allocatable) * 100, usedBytes: requested, capacityBytes: allocatable}
	}
	if snap.OTel == nil {
		return nil
	}
	switch item.Kind {
	case model.CapacityKindVolume:
		for _, v := range snap.OTel.VolumesNow {
			if v.Namespace == item.Subject.Namespace && v.PVC == item.Subject.Name && v.CapacityBytes > 0 {
				return &liveReading{pct: float64(v.UsedBytes) / float64(v.CapacityBytes) * 100, usedBytes: v.UsedBytes, capacityBytes: v.CapacityBytes}
			}
		}
	case model.CapacityKindNodeMemory, model.CapacityKindNodeDisk, model.CapacityKindMachineDisk:
		hosts := snap.OTel.MetricsNodes
		if item.Kind == model.CapacityKindMachineDisk {
			hosts = snap.OTel.Machines
		}
		for i := range hosts {
			nm := &hosts[i]
			if nm.NodeName != item.Subject.Name {
				continue
			}
			if item.Kind == model.CapacityKindNodeMemory {
				if slices.Contains(nm.Unavailable, metrics.SectionMemory) || nm.Memory.TotalBytes <= 0 {
					return nil
				}
				return &liveReading{pct: nm.Memory.UsagePct, usedBytes: nm.Memory.TotalBytes - nm.Memory.AvailableBytes, capacityBytes: nm.Memory.TotalBytes}
			}
			if slices.Contains(nm.Unavailable, metrics.SectionDisks) {
				return nil
			}
			for _, disk := range nm.Disks {
				if disk.MountPoint == item.Mount && disk.TotalBytes > 0 {
					return &liveReading{pct: disk.UsagePct, usedBytes: disk.TotalBytes - disk.AvailBytes, capacityBytes: disk.TotalBytes}
				}
			}
		}
	}
	return nil
}
