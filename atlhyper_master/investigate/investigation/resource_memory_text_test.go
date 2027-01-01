package investigation

import (
	"strings"
	"testing"
	"time"
)

// 给模型的内存读数：不到 1 GiB 用 MiB（整数），1 GiB 及以上用 GiB 一位小数
func TestMemoryText_MiBBelowOneGiB(t *testing.T) {
	for _, c := range []struct {
		bytes float64
		want  string
	}{
		{128 << 20, "128 MiB"},
		{900 << 20, "900 MiB"},
		{1 << 30, "1.0 GiB"},
		{1.5 * (1 << 30), "1.5 GiB"},
		{54.8 * (1 << 20), "55 MiB"},
		{0, "0 MiB"},
		{1023.8 * (1 << 20), "1.0 GiB"}, // 按 MiB 取整已到 1024：换成 GiB
	} {
		if got := memoryText(c.bytes); got != c.want {
			t.Errorf("memoryText(%.0f) = %q，应为 %q", c.bytes, got, c.want)
		}
	}
}

// Pod 内存一行：上限与用量同一条单位规则（128 MiB 上限的 Pod 不再全是 0.1 GiB）
func TestPodMemoryRender_SmallPodInMiB(t *testing.T) {
	at := time.Date(2026, 12, 11, 13, 25, 0, 0, time.UTC)
	limit, ratio := float64(128<<20), 42.8
	p := podMemory{pod: "ns-a/pod/web-1", limit: &limit, maxRatio: &ratio,
		sum: trendSummary{first: 31 << 20, last: 40 << 20, min: 20 << 20, max: 54.8 * (1 << 20), firstAt: at, lastAt: at, minAt: at, maxAt: at, points: 60, trend: "基本平稳"}}
	got := p.render(time.UTC)
	for _, want := range []string{"内存起 31 MiB → 止 40 MiB", "最低 20 MiB", "最高 55 MiB", "上限 128 MiB", "最高占上限 42.8%"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：%s", want, got)
		}
	}
	if strings.Contains(got, "GiB") {
		t.Errorf("不到 1 GiB 不写 GiB：%s", got)
	}
}
