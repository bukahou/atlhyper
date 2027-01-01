package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 给 AI 的事件计数：先按测试工具名单去掉主体在名单命名空间里的事件（查询层，见 aiops.IncidentQueryOpts.ExcludeSubjectNamespaces），
// 再分页、计数：总数不随条数上限变，与「集群里根本没有这些事件」时一样

// listIncidentsForAI 按 opts 取一页（limit 条）并数总数，列表与总数都已去掉名单里的
func listIncidentsForAI(ctx context.Context, d Deps, opts aiops.IncidentQueryOpts, limit int) ([]*aiops.Incident, int, error) {
	opts.Limit, opts.ExcludeSubjectNamespaces = limit, hiddenOf(ctx).Namespaces
	list, total, err := d.Incidents.GetAIOpsIncidents(ctx, opts)
	if err != nil {
		return nil, 0, fmt.Errorf("读事件列表失败: %w", err)
	}
	// 兜底：查询层没按名单去掉时（别的实现）列表里也不交出名单里的；总数以查询层为准
	list, _ = visibleIncidents(hiddenOf(ctx), list)
	return list, total, nil
}

// notCountedText 两个计数工具的口径：不交给 AI 的命名空间里的事件不在数里（页面里有）
const notCountedText = "测试工具所在的命名空间里的事件不交给 AI，也不算进这些数（页面算），所以数可能比页面少；不要拿别的数补齐这个差。"

type incidentsOverviewParams struct{}

// IncidentsOverviewReader 事件页顶部的汇总（service.QueryAIOps 满足）
type IncidentsOverviewReader interface {
	GetIncidentsOverviewExcluding(ctx context.Context, clusterID string, loc *time.Location, now time.Time, exclude []string) (*model.IncidentsOverview, error)
}

// zoneOf 调用者的时区（对话 = 提问人的设备时区）；没有为 UTC
func zoneOf(ctx context.Context) *time.Location {
	if inv, ok := toolkit.InvocationFrom(ctx); ok && inv.TimeZone != nil {
		return inv.TimeZone
	}
	return time.UTC
}

func incidentsOverviewTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[incidentsOverviewParams]{
		Name: "get_incidents_overview",
		Description: "事件页顶部的汇总，与页面同一个算法、同一份数：最近 7 天（按 tz 时区的自然日：今天和往前 6 天，last7d 与 daily）开始的事件数、" +
			"其中严重度在 severeFrom 及以上的几起；还在异常中的几起（active，不限开始时间）与各是哪一起；平均恢复时间（mttrSeconds，首次异常到最终风险回落，复发过的含几段之间已恢复的时间）" +
			"与同一批出问题的几段相加的平均（activeMeanSeconds）、各自上一周的，口径在 mttr / mttrPrevWeek（算了几起、还在异常中没算的、失联关闭没算的）；最后一起恢复的时刻；30 天内出事最多的主体。" +
			"都按归并视图数（归到源头下的不单独算）。问「这周 / 最近 7 天有几起事件」「平均多久恢复」「哪个对象最常出事」时用它，" +
			"⛔ 不要用事件列表自己数，也不要按滚动 168 小时算。" + notCountedText,
		Mentions:    []toolkit.Mention{{Tools: []string{"get_recent_incidents"}, Text: "要看各起的阶段、原因用 %s。"}},
		Permission:  toolkit.PermAIOpsRead,
		Sensitivity: toolkit.S0Shape,
		Refine:      func(*jsonschema.Schema) {},
		Handler: func(ctx context.Context, clusterID string, _ incidentsOverviewParams) (string, error) {
			if d.IncidentsOverview == nil {
				return "", errNotWired("事件汇总")
			}
			return incidentsOverview(ctx, d, clusterID, time.Now())
		},
	})
}

func incidentsOverview(ctx context.Context, d Deps, clusterID string, now time.Time) (string, error) {
	ov, err := d.IncidentsOverview.GetIncidentsOverviewExcluding(ctx, clusterID, zoneOf(ctx), now, hiddenOf(ctx).Namespaces)
	if err != nil {
		return "", fmt.Errorf("读事件汇总失败: %w", err)
	}
	if ov == nil {
		return marshal(map[string]any{"available": false})
	}
	return marshal(ov)
}
