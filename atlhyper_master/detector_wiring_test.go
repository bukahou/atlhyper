package atlhyper_master

import (
	"math"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/wiring"
)

// 设置页「和平时比」写的 σ 下限与异常检测实际用的同一份：按 aiops.UsualSigma 的结果核对，不只核对常量
func TestDetectorParams_BaselineSigmaFloor(t *testing.T) {
	p := wiring.DetectorParams(time.Minute)[model.DetectorBaseline]
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

	// 一般指标：从没波动过时 σ 取平时值的百分之几
	for _, metric := range []string{"apm_p99_latency", "apm_rps", "memory_usage", "runtime_goroutines"} {
		if got := aiops.UsualSigma(metric, 200, 0) / 200 * 100; !near(got, p.SigmaFloorPercent) {
			t.Errorf("%s：σ 下限是平时值的 %v%%，设置页写 %v%%", metric, got, p.SigmaFloorPercent)
		}
	}
	// 错误率：入口（百分数）与链路（0–1 的比例）都至少这么多个百分点
	if got := aiops.UsualSigma("error_rate", 0, 0); !near(got, p.ErrorRateSigmaFloorPoints) {
		t.Errorf("入口错误率 σ 下限 %v 个百分点，设置页写 %v", got, p.ErrorRateSigmaFloorPoints)
	}
	if got := aiops.UsualSigma("apm_error_rate", 0, 0) * 100; !near(got, p.ErrorRateSigmaFloorPoints) {
		t.Errorf("链路错误率 σ 下限 %v 个百分点，设置页写 %v", got, p.ErrorRateSigmaFloorPoints)
	}
	// 累计重启次数不设下限（设置页另写一句）
	for _, metric := range []string{"restart_count", "max_container_restarts"} {
		if got := aiops.UsualSigma(metric, 7, 0); got != 0 {
			t.Errorf("%s 不应有 σ 下限，实际 %v", metric, got)
		}
	}
	if p.SlowP99Ms <= 0 || p.ErrorLogCount <= 0 || p.ErrorLogSeconds <= 0 || p.OverUsualTimes <= 0 {
		t.Errorf("两条固定的线要随参数下发：%+v", p)
	}
	if p.SigmaFloorPercent <= 0 || p.ErrorRateSigmaFloorPoints <= 0 {
		t.Errorf("下限要随参数下发：%+v", p)
	}
}

// 设置页「容器出问题」写的三个时长取自检测自己的常量：刚崩溃过算多久、重新就绪后稳定多久提前不算、之前多久内崩过的不提前
func TestDetectorParams_ContainerRecentCrash(t *testing.T) {
	p := wiring.DetectorParams(time.Minute)[model.DetectorContainer]
	if p.RecentCrashSeconds != int(baseline.RecentCrashWindow.Seconds()) {
		t.Errorf("recentCrashSeconds = %d，want %v", p.RecentCrashSeconds, baseline.RecentCrashWindow)
	}
	if p.RecentCrashStableSeconds != int(baseline.RecentCrashStableReady.Seconds()) || p.RecentCrashStableSeconds <= 0 {
		t.Errorf("recentCrashStableSeconds = %d，want %v", p.RecentCrashStableSeconds, baseline.RecentCrashStableReady)
	}
	if p.RecentCrashRepeatSeconds != int(baseline.RepeatCrashWindow.Seconds()) || p.RecentCrashRepeatSeconds <= 0 {
		t.Errorf("recentCrashRepeatSeconds = %d，want %v", p.RecentCrashRepeatSeconds, baseline.RepeatCrashWindow)
	}
}
