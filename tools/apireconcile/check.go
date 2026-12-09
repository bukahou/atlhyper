package main

import (
	"fmt"
	"sort"
)

// gapStates 算差集的路由状态：页面没有确定地调用它
var gapStates = map[RouteState]bool{
	StateNotCalled:         true,
	StateCalledUnreachable: true,
	StateCalledAmbiguous:   true,
	StateCalledPathOnly:    true,
}

// gapKey 一条差集的键（pending.go 的写法）：类别 + 方法 + 路径；解析不出的调用用文件与原文
func gapKey(kind, method, rest string) string {
	if method == "" {
		method = "?"
	}
	return kind + " " + method + " " + rest
}

const (
	gapWebUnmatched  = "web_unmatched"
	gapWebUnresolved = "web_unresolved"
)

// gapHints 各类差集该怎么处理
var gapHints = map[string]string{
	string(StateNotCalled):         "页面该调就接上；本来就不该由页面调的进 no_ui.go 写明原因",
	string(StateCalledUnreachable): "只在页面用不到的函数里调用：接到页面上，或删掉没人用的函数",
	string(StateCalledAmbiguous):   "只被带 {} 的调用对上、说不准调的是哪条：把前端的地址写具体",
	string(StateCalledPathOnly):    "只对上路径、前端那处的方法认不出：改成对账工具认得的请求写法（见 api-calls.mjs 头注释）",
	gapWebUnmatched:                "前端调用了后端没有的地址或方法：去掉调用，或补上路由",
	gapWebUnresolved:               "认出在发请求但地址解析不出：改成对账工具认得的写法（见 api-calls.mjs 头注释）",
}

type gap struct{ kind, key string }

// gaps 路由表与前端调用之间的全部差集，按键排序。规格与路由表之间的差集不在这里：由网关的规格测试守（go test）
func gaps(res Result) []gap {
	var out []gap
	for _, r := range res.Routes {
		if gapStates[r.State] {
			out = append(out, gap{string(r.State), gapKey(string(r.State), r.Method, r.Path)})
		}
	}
	for _, u := range res.WebUnmatched {
		out = append(out, gap{gapWebUnmatched, gapKey(gapWebUnmatched, u.Method, u.Path)})
	}
	for _, u := range res.WebUnresolved {
		out = append(out, gap{gapWebUnresolved, gapKey(gapWebUnresolved, "", u.File+" "+u.Text)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out
}

// Check 对账结果与「待定」名单比对，返回不通过的理由（空 = 通过）：
// 名单外的差集、名单里已经不是差集的条目、名单里没写原因的条目、「不需要界面」名单本身的错（过期、前端却在调）
func Check(res Result, pending map[string]string) []string {
	var problems []string
	current := map[string]bool{}
	for _, g := range gaps(res) {
		current[g.key] = true
		if _, ok := pending[g.key]; !ok {
			problems = append(problems, fmt.Sprintf("新差集：%s —— %s；一时定不了的进 pending.go 并写明原因", g.key, gapHints[g.kind]))
		}
	}
	var stale []string
	for k, reason := range pending {
		if !current[k] {
			stale = append(stale, fmt.Sprintf("已经不是差集：%s —— 从 pending.go 删掉", k))
		} else if reason == "" {
			stale = append(stale, fmt.Sprintf("没写原因：%s（pending.go）", k))
		}
	}
	sort.Strings(stale)
	problems = append(problems, stale...)
	for _, e := range res.NoUIStale {
		problems = append(problems, fmt.Sprintf("no_ui.go 里的 %s 已不在路由表 —— 删掉", e.Key))
	}
	for _, r := range res.NoUICalled {
		problems = append(problems, fmt.Sprintf("no_ui.go 里的 %s 前端却在调 —— 从名单拿掉，或去掉前端的调用", routeKey(r.Method, r.Path)))
	}
	return problems
}
