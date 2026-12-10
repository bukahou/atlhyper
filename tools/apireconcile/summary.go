package main

import (
	"fmt"
	"io"
	"strings"
)

// stateTitles 摘要里各状态的标题；called 只给条数，不逐条列
var stateTitles = map[RouteState]string{
	StateNotCalled:         "后端有、前端没调用",
	StateCalledUnreachable: "前端有调用、但只在页面用不到的函数里",
	StateCalledAmbiguous:   "只被带 {} 的调用对上（同样对得上的还有别的路由）",
	StateCalledPathOnly:    "只对上路径（前端那处的方法未知）",
	StateCalled:            "前端在调用",
	StateNoUI:              "不需要界面（名单：tools/apireconcile/no_ui.go）",
}

// writeSummary 给人看的摘要
func writeSummary(w io.Writer, res Result) {
	c := res.Counts
	fmt.Fprintf(w, "三份清单：路由表 %d 条 · 规格 %d 个接口 · 前端调用 %d 处（%d 种方法 + 路径，解析不出 %d 处）\n",
		c.Routes, c.SpecOperations, c.WebCalls, c.WebDistinct, c.WebUnresolved)

	byState := map[RouteState][]RouteStatus{}
	for _, r := range res.Routes {
		byState[r.State] = append(byState[r.State], r)
	}
	for _, s := range routeStateOrder {
		list := byState[s]
		fmt.Fprintf(w, "\n## %s：%d 条\n", stateTitles[s], len(list))
		if s == StateCalled {
			continue
		}
		for _, r := range list {
			fmt.Fprintf(w, "  %s%s\n", routeLine(r), routeNote(r))
		}
	}

	fmt.Fprintf(w, "\n## 规格有、后端没注册：%d 个\n", len(res.SpecNotRegistered))
	for _, op := range res.SpecNotRegistered {
		fmt.Fprintf(w, "  %-7s %s  %s\n", op.Method, op.Path, op.Summary)
	}
	fmt.Fprintf(w, "\n## 后端有、规格没写：%d 条\n", len(res.RegisteredNotInSpec))
	for _, r := range res.RegisteredNotInSpec {
		fmt.Fprintf(w, "  %s\n", routeLine(r))
	}
	fmt.Fprintf(w, "\n## 前端调用了、后端没有：%d 处\n", len(res.WebUnmatched))
	for _, u := range res.WebUnmatched {
		method := u.Method
		if method == "" {
			method = "?"
		}
		note := "没有这个路径"
		if u.Reason == UnmatchMethod {
			note = "方法不对，这个路径只有 " + strings.Join(u.RouteMethods, " / ")
		}
		fmt.Fprintf(w, "  %-7s %s  %s:%d  %s\n", method, u.Path, u.File, u.Line, note)
	}
	fmt.Fprintf(w, "\n## 认出在发请求、地址解析不出：%d 处\n", len(res.WebUnresolved))
	for _, u := range res.WebUnresolved {
		fmt.Fprintf(w, "  %s:%d  %s\n", u.File, u.Line, u.Text)
	}
	fmt.Fprintf(w, "\n## 名单里有、路由表已没有：%d 条\n", len(res.NoUIStale))
	for _, e := range res.NoUIStale {
		fmt.Fprintf(w, "  %s  （%s）\n", e.Key, e.Reason)
	}
	fmt.Fprintf(w, "\n## 名单里有、前端却在调：%d 条\n", len(res.NoUICalled))
	for _, r := range res.NoUICalled {
		fmt.Fprintf(w, "  %s%s\n", routeLine(r), callRefsText(r.CalledBy))
	}
}

func routeLine(r RouteStatus) string {
	perm := r.Permission
	if perm == "" {
		perm = "无需主体"
	}
	line := fmt.Sprintf("%-7s %s  [%s]", r.Method, r.Path, perm)
	if !r.InSpec {
		line += "  （规格里没有）"
	}
	if r.Summary != "" {
		line += "  " + r.Summary
	}
	return line
}

func routeNote(r RouteStatus) string {
	switch r.State {
	case StateNoUI:
		return "\n      不需要界面：" + r.NoUIReason
	case StateNotCalled, StateCalled:
		return ""
	default:
		return callRefsText(r.CalledBy)
	}
}

func callRefsText(refs []CallRef) string {
	if len(refs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(refs))
	for _, ref := range refs {
		parts = append(parts, fmt.Sprintf("%s:%d", ref.File, ref.Line))
	}
	return "\n      调用处：" + strings.Join(parts, "、")
}
