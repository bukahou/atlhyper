package core

import (
	"testing"

	"AtlHyper/model_v3/apm"
)

// checkoutPool 第 i 轮 checkout 的连接池：saturated(i) 为真时在用到上限且有请求排队
func checkoutPool(saturated func(i int) bool) func(i int) *apm.ServiceRuntimeNow {
	return func(i int) *apm.ServiceRuntimeNow {
		used, limit, pending := 1.0, 10.0, 0.0
		if saturated(i) {
			used, pending = 10, 3
		}
		return &apm.ServiceRuntimeNow{Namespace: "shop", Service: "checkout", Language: "go",
			Pools: []apm.RuntimePoolNow{{Name: "db", Used: &used, Max: &limit, Pending: &pending}}}
	}
}

// 服务一直没有新请求（服务统计每轮是同一批），这期间运行时的新证据（第 11 轮起连接池占满）照常推进：持续 2 分钟后开立。
// 服务统计那几项只是这一轮没有新证据，不挡同一服务别的来源（一个连接池占满的风险到警告为止，不到升级线）
func TestServiceEvidence_RuntimeAdvancesWhileReadingsRepeat(t *testing.T) {
	run := runReadings(t, readingCase{spans: 1000, latest: fixedLatest,
		runtime: checkoutPool(func(i int) bool { return i > 10 })})
	t.Logf("变化 %v、最后状态 %s", run.changes, run.state)
	if len(run.changes) == 0 || run.changes[0] != "created@3m50s" {
		t.Errorf("连接池第 11 轮（1m50s）起占满，服务统计重复时也应在 3m50s 开立：%v", run.changes)
	}
}

// 对照：服务统计每轮是同一批、运行时一直正常：不开事件（与只看服务统计时相同）
func TestServiceEvidence_RepeatingReadingsAloneStayQuiet(t *testing.T) {
	run := runReadings(t, readingCase{spans: 1000, errors: 1000, latest: fixedLatest,
		runtime: checkoutPool(func(int) bool { return false })})
	t.Logf("变化 %v", run.changes)
	if len(run.changes) != 0 {
		t.Errorf("同一批失败请求、运行时正常，不应开事件：%v", run.changes)
	}
}
