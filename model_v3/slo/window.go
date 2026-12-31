package slo

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// IngressRecentWindow 入口「现在」的读数（请求量、错误率、延迟分位）按最近这么久算：Agent 每次刷新时查这一段，
// 全站与各入口每分钟的点记的是那一分钟里最后一次查到的值
const IngressRecentWindow = 5 * time.Minute

// Windows Agent 预先算好的 SLO 统计窗口（只有这些，按长度排序）；Agent 的采集配置以这一份为准。
// Master 的接口参数校验、AI 工具的参数枚举用 ViewWindows（多两档）
var Windows = []string{"1h", "6h", "24h", "3d", "7d"}

// LongWindows 更长的两档（按长度排序）：ClickHouse 只留 7 天，由主控存着的各小时合出来，⛔ 不进 Windows（那是 Agent 每轮要算的）
var LongWindows = []string{"30d", "90d"}

// ViewWindows 页面与 AI 能看的全部窗口（按长度排序）
func ViewWindows() []string { return slices.Concat(Windows, LongWindows) }

// IsLongWindow 是不是由主控存着的各小时合出来的一档
func IsLongWindow(window string) bool { return slices.Contains(LongWindows, window) }

// DefaultWindow 没指定窗口时用的窗口
const DefaultWindow = "24h"

// ErrUnknownWindow 不是 Agent 预先算好的窗口
var ErrUnknownWindow = errors.New("不是可用的 SLO 窗口")

// CheckWindow 窗口是否在列表里；不在时返回的错误里列出可选值
func CheckWindow(window string) error { return checkWindow(window, Windows) }

// CheckViewWindow 同 CheckWindow，连同更长的两档
func CheckViewWindow(window string) error { return checkWindow(window, ViewWindows()) }

func checkWindow(window string, allowed []string) error {
	if slices.Contains(allowed, window) {
		return nil
	}
	return fmt.Errorf("%w：%q，可选 %s", ErrUnknownWindow, window, strings.Join(allowed, " / "))
}

// 顶栏的时间范围对不上预先算好的窗口时怎么换的（页面据此写明「显示的是…」）
const (
	WindowExact   = ""        // 正好是这一档
	WindowRounded = "rounded" // 没有这一档：用了能盖住它的最短一档
	WindowLongest = "longest" // 比最长的一档还长：用了最长的一档
	WindowCustom  = "custom"  // 终点不在现在的时段：窗口都是「到现在为止」，用默认窗口
)

// WindowBucket 一档窗口按时间分格时一格多长（Agent 按它采历史，Master 按它画按时间的分布）；不认识的窗口为 0
func WindowBucket(w string) time.Duration {
	return windowBuckets[w]
}

// windowBuckets 各档的格宽：短窗口细、长窗口粗，每档 12–28 格；更长的两档一天一格（与存着的按天同一个分法）
var windowBuckets = map[string]time.Duration{
	"1h": 5 * time.Minute, "6h": 30 * time.Minute, "24h": time.Hour, "3d": 3 * time.Hour, "7d": 6 * time.Hour,
	"30d": 24 * time.Hour, "90d": 24 * time.Hour,
}

// WindowDuration 一档窗口有多长（ViewWindows 里的写法：小时 h、天 d）
func WindowDuration(w string) time.Duration {
	n, err := strconv.Atoi(w[:len(w)-1])
	if err != nil {
		return 0
	}
	if strings.HasSuffix(w, "d") {
		return time.Duration(n) * 24 * time.Hour
	}
	return time.Duration(n) * time.Hour
}

// TargetWindow SLO 目标的滚动窗口（天）对应的那一档（1 天 → 24h、3 天 → 3d、7 天 → 7d、30 天 → 30d、90 天 → 90d）；
// 没有正好这么长的一档时 ok = false（不拿别的窗口顶替）
func TargetWindow(days int) (window string, ok bool) {
	if days <= 0 {
		return "", false
	}
	for _, w := range ViewWindows() {
		if WindowDuration(w) == time.Duration(days)*24*time.Hour {
			return w, true
		}
	}
	return "", false
}

// WindowFor 一段时间（长度、终点是不是现在）→ 用快照里的哪一档窗口、怎么换的
func WindowFor(span time.Duration, endsNow bool) (window, note string) {
	if !endsNow {
		return DefaultWindow, WindowCustom
	}
	return shortestCovering(span, Windows)
}

const (
	// nowSlack 自己选的一段：终点离现在这么近，算「到现在为止」
	nowSlack = time.Minute
	// longSpanSlack 更长的两档按天选：跨过夏令时会差一小时，照样是正好 30 天、90 天
	longSpanSlack = time.Hour
)

// ViewWindowFor 顶栏的时间范围（多长、终点在多久以前）→ 用哪一档窗口、怎么换的：同 WindowFor，连同更长的两档。
// 更长的两档一天才一格，终点在一格以内都算到现在：自己选的一段选定之后终点就不动了，不能过一分钟换成另一档
func ViewWindowFor(span, ago time.Duration) (window, note string) {
	slack := nowSlack
	if span > WindowDuration(Windows[len(Windows)-1]) {
		slack = WindowBucket(LongWindows[0])
	}
	for _, w := range LongWindows {
		if d := WindowDuration(w); (span - d).Abs() <= longSpanSlack {
			span = d
		}
	}
	if ago > slack {
		return DefaultWindow, WindowCustom
	}
	return shortestCovering(span, ViewWindows())
}

// shortestCovering 能盖住这一段的最短一档；都盖不住时用最长的一档
func shortestCovering(span time.Duration, windows []string) (window, note string) {
	for _, w := range windows {
		switch d := WindowDuration(w); {
		case d == span:
			return w, WindowExact
		case d > span:
			return w, WindowRounded
		}
	}
	return windows[len(windows)-1], WindowLongest
}
