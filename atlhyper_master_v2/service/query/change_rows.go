package query

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/releasecompare"
)

// changeRowsSlack 取几行时先多取几条：同一次发布的几个组件合成一行后仍够数
const changeRowsSlack = 40

// ListChangeRows 变更列表的行（同一次发布的几个组件合成一行）；offset 与 limit 都按行数。
// 每次都从时间窗里最新的一条合起，同一个时间窗往前翻页时一次发布不会被切成两行
func (q *ChangeQuery) ListChangeRows(ctx context.Context, in model.ChangeListQuery) (*model.ChangeRowsResponse, error) {
	want := in.Offset + in.Limit
	flat := in
	flat.Offset = 0
	for flat.Limit = want + changeRowsSlack; ; flat.Limit *= 2 {
		res, err := q.ListChanges(ctx, flat)
		if err != nil {
			return nil, err
		}
		rows := changes.ReleaseRows(res.Items)
		if res.NextOffset != nil && !rowsSettled(rows, want, res.Items) {
			continue
		}
		out := &model.ChangeRowsResponse{Rows: rows[min(in.Offset, len(rows)):min(want, len(rows))], Total: res.Total, Filters: res.Filters, RecordedSince: res.RecordedSince}
		if len(rows) > want {
			out.NextOffset = &want
		}
		for i := range out.Rows {
			out.Rows[i].After = releasecompare.AfterOf(out.Rows[i].Items, q.clock())
		}
		return out, nil
	}
}

// rowsSettled 前 want 行不会再变：后面还有别的行，且取到的已经早过最后那一行还可能并进来的时间
func rowsSettled(rows []model.ChangeRow, want int, items []model.ChangeItem) bool {
	if len(rows) <= want {
		return false
	}
	last, err1 := time.Parse(time.RFC3339, rows[want-1].At)
	oldest, err2 := time.Parse(time.RFC3339, items[len(items)-1].At)
	return err1 != nil || err2 != nil || last.Sub(oldest) > changes.ReleaseWithin
}
