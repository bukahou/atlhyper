// earlier.go 看得更远：预测只用最近 Params.HistoryDays 天每天的最大值；再往前的由主控存着的按天的历史给，只给人看，⛔ 不进预测。

package capacity

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/history"
	"AtlHyper/model_v3/machine"
)

// EarlierDays 主控存着的按天的历史（hourstats.Service 满足）
type EarlierDays interface {
	MachineHistory(ctx context.Context, clusterID, node string, from, to time.Time) (*model.NodeMetricsHistoryResponse, error)
}

// SetEarlierDays 接上更早的历史；没接时预测的详情不带 earlier
func (s *Service) SetEarlierDays(src EarlierDays) { s.earlier = src }

// withEarlier 预测用的那几天之前的每天最大值。存着的按 1 分钟的读数取最高，预测按 5 分钟的平均取，所以会略高一点。
// 存储卷与集群申请量没有存；读不出来时写明，预测照给
func (s *Service) withEarlier(ctx context.Context, clusterID string, d *model.CapacityForecastDetail) {
	node := d.Item.Subject.Name
	switch d.Item.Kind {
	case model.CapacityKindNodeMemory, model.CapacityKindNodeDisk, model.CapacityKindNodeDataDisk:
	case model.CapacityKindMachineDisk, model.CapacityKindMachineDataDisk:
		node = machine.HostID(node)
	default:
		return
	}
	if s.earlier == nil {
		return
	}
	d.Earlier = &model.CapacityEarlier{Points: []model.CapacityPoint{}}
	now := s.now().UTC()
	h, err := s.earlier.MachineHistory(ctx, clusterID, node, now.Add(-history.KeepDays), now)
	if err != nil {
		log.Warn("读更早的用量失败，预测照给", "cluster", clusterID, "key", d.Item.Key, "err", err)
		d.Earlier.Unread = true
		return
	}
	d.Earlier.DataFrom = h.DataFrom
	points := h.Data["memory"]
	if d.Item.Kind != model.CapacityKindNodeMemory {
		points = nil
		for _, m := range h.Mounts {
			if m.Mount == d.Item.Mount {
				points = m.Used
			}
		}
	}
	for _, p := range points {
		at, err := time.Parse(time.RFC3339, p.Timestamp)
		if err != nil || p.Max == nil {
			continue
		}
		if day := at.UTC().Format(dayLayout); len(d.History) == 0 || day < d.History[0].Day {
			d.Earlier.Points = append(d.Earlier.Points, model.CapacityPoint{Day: day, Value: round1(*p.Max)})
		}
	}
}
