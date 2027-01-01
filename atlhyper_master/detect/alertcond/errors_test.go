package alertcond

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

const fpTimeout = "0123456789abcdef"

type fakeErrors struct {
	recent  map[time.Duration]model.ErrorRecentCount
	ready   bool
	series  *model.ErrorCountSeries
	windows []time.Duration
	step    time.Duration
}

func (f *fakeErrors) RecentErrorCount(_ context.Context, _, fp string, window time.Duration) (model.ErrorRecentCount, bool, error) {
	f.windows = append(f.windows, window)
	if fp != fpTimeout {
		return model.ErrorRecentCount{}, false, nil
	}
	return f.recent[window], f.ready, nil
}

func (f *fakeErrors) ErrorCountSeries(_ context.Context, _, fp string, _, _ time.Time, step time.Duration) (*model.ErrorCountSeries, error) {
	f.step = step
	if fp != fpTimeout {
		return nil, model.ErrErrorGroupNotFound
	}
	return f.series, nil
}

func errorInput(metric string, threshold float64) model.ConditionInput {
	return model.ConditionInput{ClusterID: "c1", Name: "库存超时", Source: model.ConditionSourceErrorGroup,
		Target: model.ConditionTarget{Kind: model.ConditionTargetErrorGroup, Name: fpTimeout}, Metric: metric, Op: model.ConditionOpAbove,
		Threshold: ptr(threshold), ForSeconds: ptr(0), Severity: severity.High, Enabled: ptr(true)}
}

// 错误次数：按指标的时间段数（5 分钟 / 15 分钟 / 1 小时）；读数落在这种错误所属的服务上；数不了时没有读数
func TestService_ErrorCondition(t *testing.T) {
	h := newHarness(t)
	errs := &fakeErrors{ready: true, recent: map[time.Duration]model.ErrorRecentCount{
		5 * time.Minute:  {Service: "checkout", Namespace: "shop", Count: 7},
		15 * time.Minute: {Service: "checkout", Namespace: "shop", Count: 2},
	}}
	h.svc.SetErrors(errs)
	ctx := context.Background()
	c, err := h.svc.Create(ctx, errorInput("error_group.count_5m", 3), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if c.Threshold.Unit != model.UnitCount || c.Current == nil || c.Current.Value != 7 || !c.Current.Breached || c.Current.Entity != "shop/service/checkout" {
		t.Errorf("5 分钟内 7 次：%+v", c.Current)
	}
	if c, _ := h.svc.Create(ctx, errorInput("error_group.count_15m", 3), "alice"); c.Current == nil || c.Current.Value != 2 || c.Current.Breached {
		t.Errorf("15 分钟按自己的时间段数：%+v", c.Current)
	}
	h.advance(30 * time.Second)
	if k := h.sink.kinds(); len(k) == 0 || k[0] != aiops.TransitionCreated || h.sink.risks[0].SubjectKey != "shop/service/checkout" {
		t.Errorf("过线开事件，主体是服务：%v", k)
	}
	errs.ready = false
	if c, _ := h.svc.Create(ctx, errorInput("error_group.count_1h", 3), "alice"); c.Current != nil {
		t.Errorf("数不了时没有现在值：%+v", c.Current)
	}

	for name, mut := range map[string]func(*model.ConditionInput){
		"指纹写法不对": func(in *model.ConditionInput) { in.Target.Name = "checkout" },
		"带命名空间":  func(in *model.ConditionInput) { in.Target.Namespace = "shop" },
		"来源不配":   func(in *model.ConditionInput) { in.Source = model.ConditionSourceMetric },
	} {
		in := errorInput("error_group.count_5m", 3)
		mut(&in)
		if _, err := h.svc.Create(ctx, in, "alice"); !errors.Is(err, model.ErrConditionInvalid) {
			t.Errorf("%s：期望不合格，实际 %v", name, err)
		}
	}
}

// 回放：按 5 分钟一格取 7 天，每个点数「到这格末尾为止的那一段」（滚动相加）
func TestPreview_ErrorGroup(t *testing.T) {
	h := newHarness(t)
	t0 := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	errs := &fakeErrors{series: &model.ErrorCountSeries{From: t0, StepSeconds: 300, Buckets: []int64{0, 2, 2, 0, 0, 5, 0}}}
	h.svc.SetErrors(errs)
	got, err := h.svc.Preview(context.Background(), errorInput("error_group.count_15m", 3))
	if err != nil || !got.Supported || errs.step != 5*time.Minute || got.StepSeconds != 300 || got.EvaluatedPoints != 7 {
		t.Fatalf("回放：%+v %v", got, err)
	}
	// 15 分钟滚动：0 2 4 4 2 5 5 → 过 3 的是第 3、4 格（连续）与第 6、7 格（连续）
	if got.FireCount != 2 || got.Fires[0].At != t0.Add(15*time.Minute).Format(time.RFC3339) || got.Fires[0].DurationSeconds != 600 {
		t.Errorf("触发两次：%+v", got.Fires)
	}
	got, err = h.svc.Preview(context.Background(), func() model.ConditionInput {
		in := errorInput("error_group.count_5m", 3)
		in.Target.Name = "ffffffffffffffff"
		return in
	}())
	if err != nil || !got.Supported || got.FireCount != 0 {
		t.Errorf("7 天里没有这一种：一次都不触发 %+v %v", got, err)
	}
}
