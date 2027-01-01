package incidents

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/api/query/incidents/chain"
	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/shared/model"
)

// maxNICDropRows 事件开始前后那几分钟里最多读几条（一块网卡十分钟最多一条）
const maxNICDropRows = 200

// nicDropRows 变更记录里一段时间的「节点的网卡断开过」；读不到时为空，不影响故障链
func (q *AIOpsQuery) nicDropRows(ctx context.Context, clusterID string) chain.NICDropRows {
	if q.Changes == nil {
		return nil
	}
	return func(from, to time.Time) []model.ChangeItem {
		resp, err := q.Changes.ListChanges(ctx, model.ChangeListQuery{ClusterID: clusterID, From: from, To: to, Kinds: []string{record.KindNodeNICDown}, Limit: maxNICDropRows})
		if err != nil {
			chainLog.Warn("读网卡断开的记录失败，事件页不写同一时刻的断线", "cluster", clusterID, "err", err)
			return nil
		}
		return resp.Items
	}
}
