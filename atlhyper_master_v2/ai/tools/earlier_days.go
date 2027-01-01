package tools

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// earlier_days.go 「从什么时候变慢的」：前几天同一时刻怎么样，与查到的这一段并排给，连同读法。
// 读主控存着的按小时的统计，不查 ClickHouse；少了它，模型只在当天里比，会把一直就这样的说成今天才变慢

const (
	// earlierDaysBack 往前比几天（按小时的统计留得比它久）
	earlierDaysBack = 7
	// earlierDaysMaxWindow 看的这一段超过它就不比：好几个小时合起来，「同一时刻」没有意义
	earlierDaysMaxWindow = 6 * time.Hour
	// asSlow 那一天到现在的几成算「已经这么慢」；alike 相差不到这么多倍算差不多
	asSlow = 1 / 1.5
	alike  = 1.2
)

// earlierDaysText 工具说明里的读法
const earlierDaysText = "earlierDays 是前几天同一时刻（按整点小时）的请求数、错误率、P95，earlierDaysRead 是照它读出来的「从哪天起就这样」：说「从什么时候变慢」先看它，⛔ 不要只在当天里比。"

// earlierDay 前面某一天同一时刻
type earlierDay struct {
	From     string  `json:"from"` // 那一天的这一段从几点起（整点）
	Requests int64   `json:"requests"`
	ErrorPct float64 `json:"errorPct"`
	P95Ms    float64 `json:"p95Ms"`
	at       time.Time
}

// hourPick 一个整点小时里要的那几行合起来；这个小时没存着时 stored 为假
type hourPick func(ctx context.Context, hour time.Time) (rows []apm.RequestStats, stored bool, err error)

// windowBounds 查的是哪一段；w 为 nil 是默认的最近 15 分钟
func windowBounds(w *command.TimeWindow, now time.Time) (from, to time.Time, ok bool) {
	if w == nil {
		return now.Add(-apm.SnapshotWindow), now, true
	}
	if w.Since != "" {
		d, err := time.ParseDuration(w.Since)
		return now.Add(-d), now, err == nil
	}
	from, err1 := time.Parse(time.RFC3339, w.StartTime)
	to, err2 := time.Parse(time.RFC3339, w.EndTime)
	return from, to, err1 == nil && err2 == nil
}

// addEarlierDays 往结果里加前几天同一时刻的数与读法；没接上、这一段太长、一天都没存着时不加
func addEarlierDays(ctx context.Context, out map[string]any, w *command.TimeWindow, now time.Time, p95 float64, pick hourPick) error {
	from, to, ok := windowBounds(w, now)
	if !ok || pick == nil || to.Sub(from) > earlierDaysMaxWindow {
		return nil
	}
	days, err := earlierDays(ctx, from, to, pick)
	if err != nil || len(days) == 0 {
		return err
	}
	out["earlierDays"], out["earlierDaysRead"] = days, readEarlierDays(days, p95)
	return nil
}

// earlierDays 前几天 [from, to) 跨到的那几个整点小时，近的在前；请求太少（说不出 P95）的与没存着的不列
func earlierDays(ctx context.Context, from, to time.Time, pick hourPick) ([]earlierDay, error) {
	var out []earlierDay
	first := from.UTC().Truncate(time.Hour)
	for day := 1; day <= earlierDaysBack; day++ {
		back := time.Duration(day) * 24 * time.Hour
		var latency apm.LatencyCounts
		var requests, failed int64
		total := 0.0
		for h := first; h.Before(to); h = h.Add(time.Hour) {
			rows, stored, err := pick(ctx, h.Add(-back))
			if err != nil {
				return nil, fmt.Errorf("读前几天同一时刻的统计: %w", err)
			}
			if !stored {
				continue
			}
			for _, r := range rows {
				if err := latency.Add(r.Latency, r.MinNs, r.MaxNs); err != nil {
					return nil, fmt.Errorf("读前几天同一时刻的耗时: %w", err)
				}
				requests, failed, total = requests+r.Count, failed+r.Errors, total+r.Total()
			}
		}
		if requests < aiops.MinServiceRequests {
			continue
		}
		at := first.Add(-back)
		out = append(out, earlierDay{at: at, From: at.Format(time.RFC3339), Requests: int64(math.Round(total)), P95Ms: apm.RoundTo(latency.QuantileMs(0.95), 2),
			ErrorPct: math.Round(float64(failed)/float64(requests)*10000) / 100})
	}
	return out, nil
}

// readEarlierDays 现在的 P95 与前几天同一时刻比：从哪天起就这么慢，还是今天才慢的
func readEarlierDays(days []earlierDay, now float64) string {
	if now <= 0 {
		return ""
	}
	slow := 0
	for slow < len(days) && days[slow].P95Ms >= now*asSlow {
		slow++
	}
	ms := func(v float64) string { return fmt.Sprintf("%.0f 毫秒", v) }
	low, high := days[0].P95Ms, days[0].P95Ms
	for _, d := range days {
		low, high = min(low, d.P95Ms), max(high, d.P95Ms)
	}
	switch {
	case slow == len(days) && now <= high*alike:
		return fmt.Sprintf("前面有数的 %d 天，同一时刻的 P95 是 %s 到 %s，现在 %s，差不多：不是今天才变慢的，看不出是哪天开始的", len(days), ms(low), ms(high), ms(now))
	case slow == len(days):
		return fmt.Sprintf("前面有数的 %d 天，同一时刻的 P95 是 %s 到 %s，现在 %s，比它们都慢一些", len(days), ms(low), ms(high), ms(now))
	case slow == 0:
		return fmt.Sprintf("前一次有数的 %s 同一时刻 P95 是 %s，现在 %s：是那之后变慢的", days[0].From, ms(days[0].P95Ms), ms(now))
	}
	since, before := days[slow-1], days[slow]
	return strings.TrimSpace(fmt.Sprintf("从 %s 起同一时刻就已经这么慢（P95 %s），再早的 %s 还是 %s：不是今天才变慢的", since.From, ms(since.P95Ms), before.From, ms(before.P95Ms)))
}

// serviceHours 一个服务（链路里的名字；env 为空 = 各环境合起来）一个整点小时的统计
func (d Deps) serviceHours(clusterID, namespace, name, env string) hourPick {
	if d.ServiceHours == nil {
		return nil
	}
	return func(ctx context.Context, hour time.Time) ([]apm.RequestStats, bool, error) {
		h, err := d.ServiceHours.ServicesHour(ctx, clusterID, hour)
		if err != nil || h == nil {
			return nil, false, err
		}
		var rows []apm.RequestStats
		for i := range h.Services {
			if s := &h.Services[i]; s.Name == name && s.Namespace == namespace && (env == "" || s.Environment == env) {
				rows = append(rows, s.RequestStats)
			}
		}
		return rows, true, nil
	}
}

// operationHours 同上，只看一个接口
func (d Deps) operationHours(clusterID, namespace, name, env, operation string) hourPick {
	reader, ok := d.ServiceHours.(aiops.OperationHourReader)
	if !ok {
		return nil
	}
	return func(ctx context.Context, hour time.Time) ([]apm.RequestStats, bool, error) {
		stored, ok, err := reader.OperationsHour(ctx, clusterID, hour)
		var rows []apm.RequestStats
		for i := range stored {
			if o := &stored[i]; o.Service == name && o.Namespace == namespace && o.Operation == operation && (env == "" || o.Environment == env) {
				rows = append(rows, o.RequestStats)
			}
		}
		return rows, ok, err
	}
}
