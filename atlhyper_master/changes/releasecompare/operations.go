package releasecompare

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// WideSide 看一个接口在发布前后时，一边的请求不够 VerdictMinRequests 个就把两边都放宽到这么长（每小时只有几个请求的接口，30 分钟里只有几个）
const WideSide = 6 * time.Hour

// OperationsWindow 发布前或后的一段时间里各接口的统计
type OperationsWindow struct {
	From, To   time.Time
	Operations []apm.OperationStats
}

// ReleaseOperations 一次发布前后同一个服务的各接口
type ReleaseOperations struct {
	Release       model.ServiceRelease // 带服务级的前后对比（与发布卡片同一份）
	Before, After OperationsWindow
}

// ReleaseAt 最近 lookback 里的一次发布前后，服务级与接口级的统计。at 为零值 = 最近的一次；否则取离 at 最近、相差不到一分钟的那一次。
// operation 给了时只留它，一边不够 VerdictMinRequests 个请求就两边都放宽到 WideSide（不越过前后相邻的发布）。
// 没有这次发布时为 nil；接口级按服务在链路里的命名空间与名字、环境认
func (c *Comparer) ReleaseAt(ctx context.Context, clusterID, namespace, name string, env *string, at time.Time, operation string, lookback time.Duration) (*ReleaseOperations, error) {
	now := c.d.Now().UTC()
	snap, _, items, err := c.rollouts(ctx, clusterID, namespace, name, now.Add(-lookback), now)
	if err != nil {
		return nil, err
	}
	picked, released := -1, make([]time.Time, len(items))
	for i, it := range items {
		if released[i], err = time.Parse(time.RFC3339, it.At); err != nil {
			return nil, fmt.Errorf("发布时刻 %q: %w", it.At, err)
		}
		if picked < 0 && (at.IsZero() || released[i].Sub(at).Abs() < time.Minute) {
			picked = i
		}
	}
	if picked < 0 {
		return nil, nil
	}
	when := released[picked]
	out := &ReleaseOperations{Release: model.ServiceRelease{At: items[picked].At, Change: items[picked],
		Compare: c.judge(ctx, snap, clusterID, namespace, name, items, picked, when, now)}}

	from, to := now.Add(-lookback), now // 不越过相邻的发布：那边是另一版的数
	if picked+1 < len(released) {
		from = released[picked+1]
	}
	if picked > 0 {
		to = released[picked-1]
	}
	id := tracedNameOf(snap, namespace, name)
	read := func(side time.Duration) error {
		out.Before = OperationsWindow{From: later(when.Add(-side), from), To: when}
		out.After = OperationsWindow{From: when, To: earlier(when.Add(side), to)}
		for _, w := range []*OperationsWindow{&out.Before, &out.After} {
			if err := c.operations(ctx, clusterID, id, apm.ServiceScope{Namespace: namespace, Env: env}, operation, w, now); err != nil {
				return err
			}
		}
		return nil
	}
	if err := read(Side); err != nil {
		return nil, err
	}
	if operation != "" && (requestsIn(out.Before) < int64(VerdictMinRequests) || requestsIn(out.After) < int64(VerdictMinRequests)) {
		if err := read(WideSide); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// operations 一段时间里这个服务的各接口（与服务页的接口表同一条查询）
func (c *Comparer) operations(ctx context.Context, clusterID, name string, scope apm.ServiceScope, operation string, w *OperationsWindow, now time.Time) error {
	w.Operations = nil
	if !w.To.After(w.From) {
		return nil
	}
	ttl := 30 * time.Second
	if now.Sub(w.To) > settled {
		ttl = apmwindow.CacheTTL(apmwindow.MaxWindowMinutes)
	}
	var raw json.RawMessage
	q := command.QueryTracesParams{SubAction: command.TraceListOperations, TimeWindow: command.TimeWindow{StartTime: w.From.UTC().Format(time.RFC3339), EndTime: w.To.UTC().Format(time.RFC3339)}}
	if err := c.d.APM.RunInto(ctx, clusterID, command.ActionQueryTraces, q, ttl, &raw); err != nil {
		return fmt.Errorf("查接口统计: %w", err)
	}
	var all []apm.OperationStats
	if err := json.Unmarshal(raw, &all); err != nil {
		return fmt.Errorf("%w：%v", apmwindow.ErrDecode, err)
	}
	for _, o := range apm.OperationsOf(all, name, scope) {
		if operation == "" || o.OperationName == operation {
			w.Operations = append(w.Operations, o)
		}
	}
	return nil
}

func requestsIn(w OperationsWindow) (n int64) {
	for _, o := range w.Operations {
		n += o.SpanCount
	}
	return n
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
