package slo

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Windows Agent 预先算好的 SLO 统计窗口（只有这些，按长度排序）。
// Agent 的采集配置、Master 的接口参数校验、AI 工具的参数枚举都以这一份为准；
// 前端 lib/time-range.ts 的 SLO_WINDOWS 需与它一致。
var Windows = []string{"1h", "6h", "24h", "3d", "7d"}

// DefaultWindow 没指定窗口时用的窗口
const DefaultWindow = "24h"

// ErrUnknownWindow 不是 Agent 预先算好的窗口
var ErrUnknownWindow = errors.New("不是可用的 SLO 窗口")

// CheckWindow 窗口是否在列表里；不在时返回的错误里列出可选值
func CheckWindow(window string) error {
	if slices.Contains(Windows, window) {
		return nil
	}
	return fmt.Errorf("%w：%q，可选 %s", ErrUnknownWindow, window, strings.Join(Windows, " / "))
}

// 顶栏的时间范围对不上预先算好的窗口时怎么换的（页面据此写明「显示的是…」）
const (
	WindowExact   = ""        // 正好是这一档
	WindowRounded = "rounded" // 没有这一档：用了能盖住它的最短一档（比最长一档还长时用最长一档）
	WindowCustom  = "custom"  // 终点不在现在的时段：窗口都是「到现在为止」，用默认窗口
)

// WindowDuration 一档窗口有多长（Windows 里的写法：小时 h、天 d）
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

// TargetWindow SLO 目标的滚动窗口（天）对应的那一档预先算好的窗口（1 天 → 24h、3 天 → 3d、7 天 → 7d）；
// 没有正好这么长的一档时 ok = false（不拿别的窗口顶替）
func TargetWindow(days int) (window string, ok bool) {
	if days <= 0 {
		return "", false
	}
	for _, w := range Windows {
		if WindowDuration(w) == time.Duration(days)*24*time.Hour {
			return w, true
		}
	}
	return "", false
}

// WindowFor 顶栏的时间范围（长度、终点是不是现在）→ 用哪一档窗口、怎么换的
func WindowFor(span time.Duration, endsNow bool) (window, note string) {
	if !endsNow {
		return DefaultWindow, WindowCustom
	}
	for _, w := range Windows {
		d := WindowDuration(w)
		if d == span {
			return w, WindowExact
		}
		if d > span {
			return w, WindowRounded
		}
	}
	return Windows[len(Windows)-1], WindowRounded
}
