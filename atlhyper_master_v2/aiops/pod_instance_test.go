package aiops

import (
	"strings"
	"testing"
	"time"
)

// 重启 0 次且没有上一次结束的记录才算「这个实例上没有记录」；重启过或有原因的都不算
func TestHasNoTerminationRecord(t *testing.T) {
	cases := []struct {
		restarts int32
		reason   string
		want     bool
	}{
		{0, "", true},
		{0, "OOMKilled", false},
		{2, "", false},
		{1, "Error", false},
	}
	for _, c := range cases {
		if got := HasNoTerminationRecord(c.restarts, c.reason); got != c.want {
			t.Errorf("HasNoTerminationRecord(%d, %q) = %v，应为 %v", c.restarts, c.reason, got, c.want)
		}
	}
}

// 「没有记录」只说这个 Pod 实例上没有：⛔ 不写成「没有被结束过」
func TestNoTerminationRecordWording(t *testing.T) {
	if !strings.Contains(NoTerminationRecord, "这个 Pod 实例上没有") || !strings.Contains(NoTerminationRecord, "不等于没被结束过") {
		t.Errorf("要写明只说明这个实例上没有：%q", NoTerminationRecord)
	}
	if strings.Contains(NoTerminationRecord, "没有被结束过") {
		t.Errorf("不得写成没有被结束过：%q", NoTerminationRecord)
	}
}

// Pod 的创建时刻：晚于所看的时间段起点时写明是在那之后创建的（可能被删掉重建过），之前实例的结束记录看不到；
// 早于起点时只写创建时刻与「早于」；不知道起点时把这条规则写给读的人；创建时刻不知道时照实写
func TestDescribePodInstance(t *testing.T) {
	created := time.Date(2026, 12, 8, 5, 57, 30, 0, time.UTC)
	since := time.Date(2026, 12, 8, 2, 20, 0, 0, time.UTC)

	after := DescribePodInstance(created, since, "这次事件开始")
	for _, want := range []string{"Pod 创建于 2026-12-08T05:57:30Z", "晚于这次事件开始（2026-12-08T02:20:00Z）", "在那之后创建的", "可能被删掉重建过", "之前实例的结束记录在这里看不到"} {
		if !strings.Contains(after, want) {
			t.Errorf("创建晚于起点：缺 %q：%s", want, after)
		}
	}

	before := DescribePodInstance(since.Add(-time.Hour), since, "这次事件开始")
	if !strings.Contains(before, "Pod 创建于 2026-12-08T01:20:00Z") || !strings.Contains(before, "早于这次事件开始") {
		t.Errorf("创建早于起点：%s", before)
	}
	if strings.Contains(before, "重建") || strings.Contains(before, "看不到") {
		t.Errorf("创建早于起点时不说可能重建过：%s", before)
	}

	// 本地时区的同一时刻：照样按时刻比、按 UTC 写
	jst := time.FixedZone("JST", 9*3600)
	if got := DescribePodInstance(created.In(jst), since.In(jst), "这次事件开始"); got != after {
		t.Errorf("换了时区的同一时刻写法应相同：\n%s\n%s", got, after)
	}

	unknownSince := DescribePodInstance(created, time.Time{}, "")
	for _, want := range []string{"Pod 创建于 2026-12-08T05:57:30Z", "早于这个时刻", "之前实例的结束记录在这里看不到"} {
		if !strings.Contains(unknownSince, want) {
			t.Errorf("没有起点：缺 %q：%s", want, unknownSince)
		}
	}

	if got := DescribePodInstance(time.Time{}, since, "这次事件开始"); !strings.Contains(got, "创建时刻不知道") {
		t.Errorf("创建时刻不知道时照实写：%s", got)
	}
}
