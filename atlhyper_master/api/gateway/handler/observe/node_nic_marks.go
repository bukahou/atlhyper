package observe

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
)

var nodeLog = logger.Module("NodeMetrics")

// maxNICDropMarks 曲线上最多标多少个（一块网卡十分钟最多一条记录）
const maxNICDropMarks = 200

// NodeChanges 节点的变更记录（service.Query 满足）
type NodeChanges interface {
	ListChanges(ctx context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error)
}

// nicDropMarks 这一段里这台节点的网卡断开过的时刻，按时间先后；读不到时为空（曲线照画，不标）
func nicDropMarks(ctx context.Context, src NodeChanges, clusterID, nodeName string, start, end time.Time) []model.NICDropMark {
	marks := []model.NICDropMark{}
	if src == nil {
		return marks
	}
	resp, err := src.ListChanges(ctx, model.ChangeListQuery{ClusterID: clusterID, From: start, To: end,
		EntityKey: aiops.EntityKey("", "node", nodeName), Kinds: []string{changes.KindNodeNICDown}, Limit: maxNICDropMarks})
	if err != nil {
		nodeLog.Warn("读网卡断开的记录失败，曲线上不标", "node", nodeName, "err", err)
		return marks
	}
	for _, it := range resp.Items {
		var d struct {
			NIC   string `json:"nic"`
			Times int    `json:"times"`
		}
		if json.Unmarshal(it.Detail, &d) == nil {
			marks = append(marks, model.NICDropMark{At: it.At, NIC: d.NIC, Times: d.Times})
		}
	}
	slices.Reverse(marks) // 变更是新的在前
	return marks
}
