package core

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeGate map[model.DetectorKey]bool

func (g fakeGate) Enabled(k model.DetectorKey) bool { on, ok := g[k]; return !ok || on }

func TestQuietBaselineAnomalies(t *testing.T) {
	hot := &aiops.AnomalyResult{EntityKey: "a", MetricName: "cpu_usage", IsAnomaly: true, Score: 0.8}
	calm := &aiops.AnomalyResult{EntityKey: "b", MetricName: "cpu_usage", Score: 0.1}
	got := quietBaselineAnomalies([]*aiops.AnomalyResult{hot, calm}, noneOpen)
	if len(got) != 2 {
		t.Fatalf("结果留着，只是不算异常：%d 条", len(got))
	}
	if got[0].IsAnomaly || got[0].Score != 0 || got[1] != calm {
		t.Errorf("异常那条被压平、正常那条原样：%+v %+v", got[0], got[1])
	}
	if !hot.IsAnomaly || hot.Score != 0.8 {
		t.Error("不改原来的结果对象")
	}
}

func TestWithoutContainerAnomalies(t *testing.T) {
	in := []*aiops.AnomalyResult{
		{MetricName: "container_anomaly"}, {MetricName: "memory_pressure"}, {MetricName: "critical_event"},
	}
	got := withoutMetric(in, containerAnomalyMetric, noneOpen)
	if len(got) != 2 || got[0].MetricName != "memory_pressure" || in[0].MetricName != "container_anomaly" {
		t.Errorf("只去掉容器异常，不动原切片：%+v", got)
	}
}

func TestDetectorOn(t *testing.T) {
	e := &engine{}
	if !e.detectorOn(model.DetectorBaseline) {
		t.Error("没接开关时全开")
	}
	e.detectors = fakeGate{model.DetectorContainer: false}
	if e.detectorOn(model.DetectorContainer) || !e.detectorOn(model.DetectorBaseline) {
		t.Error("按开关")
	}
}

func noneOpen(string) bool { return false }

// 关掉检测只拦新事件：主体已有进行中事件的实体，这一路的结果照常保留，事件照常走完（不被假恢复）
func TestDetectorOffKeepsOpenIncidents(t *testing.T) {
	open := func(entity string) bool { return entity == "shop/pod/a" }
	hot := &aiops.AnomalyResult{EntityKey: "shop/pod/a", MetricName: "cpu_usage", IsAnomaly: true, Score: 0.8}
	other := &aiops.AnomalyResult{EntityKey: "shop/pod/b", MetricName: "cpu_usage", IsAnomaly: true, Score: 0.7}
	got := quietBaselineAnomalies([]*aiops.AnomalyResult{hot, other}, open)
	if !got[0].IsAnomaly || got[1].IsAnomaly {
		t.Errorf("有进行中事件的保留，其余压平：%+v %+v", got[0], got[1])
	}
	in := []*aiops.AnomalyResult{{EntityKey: "shop/pod/a", MetricName: "container_anomaly"}, {EntityKey: "shop/pod/b", MetricName: "container_anomaly"}}
	if got := withoutMetric(in, containerAnomalyMetric, open); len(got) != 1 || got[0].EntityKey != "shop/pod/a" {
		t.Errorf("容器异常只留有进行中事件的：%+v", got)
	}
}

// 「Job 失败」关着时去掉这一类确定性异常（有进行中事件的照常留着），其余确定性信号照常
func TestJobFailedDetectorOff(t *testing.T) {
	in := []*aiops.AnomalyResult{{EntityKey: "ops/job/backup-1", MetricName: baseline.JobFailedMetric}, {EntityKey: "ops/job/backup-2", MetricName: baseline.JobFailedMetric},
		{EntityKey: "shop/pod/b", MetricName: "container_anomaly"}}
	open := func(entity string) bool { return entity == "ops/job/backup-2" }
	got := withoutMetric(in, baseline.JobFailedMetric, open)
	if len(got) != 2 || got[0].EntityKey != "ops/job/backup-2" || got[1].MetricName != "container_anomaly" {
		t.Errorf("只去掉没有进行中事件的 Job 失败：%+v", got)
	}
	if !slices.Contains(model.DetectorKeys, model.DetectorJobFailed) {
		t.Error("设置页列出「Job 失败」")
	}
}
