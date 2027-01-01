package query

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/shared/model"
)

// changeRowsSlack 取几行时先多取几条：同一次发布的几个组件合成一行后仍够数
const changeRowsSlack = 40

// ListChangeRows 变更列表的行（同一次发布的几个组件合成一行）；offset 与 limit 都按行数。
// 每次都从时间窗里最新的一条合起，同一个时间窗往前翻页时一次发布不会被切成两行。
// 平常事不列时（in.WithoutRoutine）往前取到够数或时间窗取完为止，总数照样算上它们：一行都没有而总数不是 0 = 只有平常事。
// 要按天分段时（in.Zone）一页到某一天完为止：一天的不分在两页里，变差的才排得到那一天的最前面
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
		if in.WithoutRoutine {
			rows = slices.DeleteFunc(rows, func(r model.ChangeRow) bool { return changes.Routine(r.Items[0]) })
		}
		end := want
		if in.Zone != nil {
			end = dayEnd(rows, want, in.Zone)
		}
		if res.NextOffset != nil && !rowsSettled(rows, end, res.Items) {
			continue
		}
		page := rows[min(in.Offset, len(rows)):min(end, len(rows))]
		out := &model.ChangeRowsResponse{Rows: page, Total: res.Total, Filters: res.Filters, RecordedSince: res.RecordedSince}
		if len(rows) > end {
			out.NextOffset = &end
		}
		for i := range page {
			page[i].After = releasecompare.AfterOf(page[i].Items, q.clock())
		}
		if in.Zone != nil {
			out.Rows, out.Days = []model.ChangeRow{}, changeDays(page, in.Zone, len(in.Kinds) == 0 && len(in.Origins) == 0 && in.EntityKey == "")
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
