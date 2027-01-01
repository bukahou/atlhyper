package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

type queryServiceParams struct {
	Namespace   string `json:"namespace" jsonschema:"服务的命名空间"`
	Name        string `json:"name" jsonschema:"服务名（链路里的服务名，或 K8s Service 的名字）"`
	Environment string `json:"environment,omitempty"`
	TimeRange   string `json:"time_range,omitempty" jsonschema:"统计最近多久：与服务页顶栏同一种写法（如 15m、1h、24h、7d，更早的 30d、90d、365d）；不给为最近 15 分钟。与 start / end 只给一种"`
	Start       string `json:"start,omitempty" jsonschema:"统计一段绝对时间的起点（带时区偏移的 RFC 3339，如 2026-12-04T17:30:00+09:00），与 end 成对给；最早一年前"`
	End         string `json:"end,omitempty" jsonschema:"统计一段绝对时间的终点，与 start 成对给"`
	Operation   string `json:"operation,omitempty" jsonschema:"只看这个接口（按 operations 里的写法，如 POST /login）的次数、出错几次、P50 / P95 / P99"`
	Release     string `json:"release,omitempty" jsonschema:"看一次发布前后的对比：latest = 最近的一次，或那次发布的时刻（RFC 3339，取自变更记录）；可与 operation 一起给，给了它不看别的时间参数"`
}

// serviceWindowText 服务详情不带时间窗时的统计窗口（与服务页默认一致）
const serviceWindowText = "15 分钟"

// serviceWindow 这次统计哪段时间：与服务页同一个规则（apmwindow.Window）换成 Agent 的时间窗，经带下发者的指令按窗口现查；
// 默认窗口（最近 15 分钟）沿用快照，win 为 nil。text 是写进结果的窗口说明
func serviceWindow(ctx context.Context, d Deps, clusterID string, p queryServiceParams, now time.Time) (win *model.APMWindow, text string, err error) {
	w, ttl, text, err := serviceWindowOf(p, now)
	if err != nil || w == nil {
		return nil, text, err
	}
	if d.Commands == nil {
		return nil, "", errNotWired("指令通道")
	}
	win, err = apmwindow.Fetch(ctx, aiQuerier{d: d}, clusterID, *w, ttl, apmwindow.Parts{Topology: true, Operations: true})
	if err != nil {
		return nil, "", fmt.Errorf("按时间窗查服务统计失败: %w", err)
	}
	return win, text, nil
}

// serviceWindowOf 参数里的时间换成 Agent 的时间窗与缓存期；默认窗口（最近 15 分钟）w 为 nil
func serviceWindowOf(p queryServiceParams, now time.Time) (w *command.TimeWindow, ttl time.Duration, text string, err error) {
	start, end := p.Start, p.End
	if p.TimeRange != "" && (start != "" || end != "") {
		return nil, 0, "", fmt.Errorf("%w：time_range 与 start / end 只给一种", toolkit.ErrInvalidParams)
	}
	text = "最近 " + serviceWindowText
	if start != "" || end != "" {
		from, to, err := absoluteRange(start, end, absoluteRetention, now)
		if err != nil {
			return nil, 0, "", err
		}
		start, end = from.Format(time.RFC3339), to.Format(time.RFC3339)
		text = start + " 到 " + end
	}
	w, ttl, msg := apmwindow.Window(p.TimeRange, start, end)
	if msg != "" {
		return nil, 0, "", fmt.Errorf("%w：%s（如 15m、1h、24h、7d）", toolkit.ErrInvalidParams, msg)
	}
	if w != nil && w.Since != "" {
		minutes, _ := apmwindow.ParseMinutes(w.Since)
		text = "最近 " + minutesText(minutes)
	}
	return w, ttl, text, nil
}

// minutesText 分钟数写成「N 分钟 / N 小时 / N 天」
func minutesText(m int) string {
	switch {
	case m%(24*60) == 0:
		return fmt.Sprintf("%d 天", m/(24*60))
	case m%60 == 0:
		return fmt.Sprintf("%d 小时", m/60)
	}
	return fmt.Sprintf("%d 分钟", m)
}

// aiQuerier 经 Agent 的只读查询，指令带这次调用的下发者（与 query_traces 等同一条路：runCommand）
type aiQuerier struct{ d Deps }

func (q aiQuerier) RunInto(ctx context.Context, clusterID, action string, params command.QueryParams, _ time.Duration, out any) error {
	if err := params.Validate(); err != nil {
		return fmt.Errorf("%w：%v", toolkit.ErrInvalidParams, err)
	}
	raw, err := runCommand(ctx, q.d, &model.CreateCommandRequest{ClusterID: clusterID, Action: action, Source: command.SourceAI, Params: params.ToParams()})
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), out)
}
