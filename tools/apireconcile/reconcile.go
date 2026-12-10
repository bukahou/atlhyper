package main

import "sort"

// RouteState 一条路由在前端的使用情况
type RouteState string

const (
	// StateCalled 页面用得到的调用对上了它（方法与路径都对上，且只对上它）
	StateCalled RouteState = "called"
	// StateCalledUnreachable 只在页面用不到的函数里被调用
	StateCalledUnreachable RouteState = "called_unreachable"
	// StateCalledAmbiguous 只被带 {} 的调用对上，而同样对得上的还有别的路由（说不准调的是哪个）
	StateCalledAmbiguous RouteState = "called_ambiguous"
	// StateCalledPathOnly 只对上路径：前端那处的方法未知（如拼给浏览器跳转的地址）
	StateCalledPathOnly RouteState = "called_path_only"
	// StateNotCalled 前端没有任何调用对上它
	StateNotCalled RouteState = "not_called"
	// StateNoUI 在「不需要界面」名单里
	StateNoUI RouteState = "no_ui"
)

// routeStateOrder 摘要与统计里的顺序
var routeStateOrder = []RouteState{StateNotCalled, StateCalledUnreachable, StateCalledAmbiguous, StateCalledPathOnly, StateCalled, StateNoUI}

// CallRef 前端调用的位置
type CallRef struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

// RouteStatus 一条已注册路由的对账结果
type RouteStatus struct {
	Method     string `json:"method"`
	Path       string `json:"path"`
	Permission string `json:"permission"`
	Audited    bool   `json:"audited"`
	InSpec     bool   `json:"inSpec"`
	// Summary 规格里这个接口的一句话说明
	Summary    string     `json:"summary,omitempty"`
	State      RouteState `json:"state"`
	NoUIReason string     `json:"noUIReason,omitempty"`
	CalledBy   []CallRef  `json:"calledBy,omitempty"`
}

// UnmatchReason 前端调用对不上路由的原因
type UnmatchReason string

const (
	// UnmatchNoRoute 没有这个路径的路由
	UnmatchNoRoute UnmatchReason = "no_route"
	// UnmatchMethod 路径对得上，方法不对
	UnmatchMethod UnmatchReason = "method_mismatch"
)

// UnmatchedCall 前端调用了、路由表里没有
type UnmatchedCall struct {
	WebCall
	Reason UnmatchReason `json:"reason"`
	// RouteMethods 方法不对时，这个路径实际注册了哪些方法
	RouteMethods []string `json:"routeMethods,omitempty"`
}

// NoUIEntry 「不需要界面」名单里的一条
type NoUIEntry struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

// Counts 三份清单与各类差集的条数
type Counts struct {
	Routes              int                `json:"routes"`
	SpecOperations      int                `json:"specOperations"`
	WebCalls            int                `json:"webCalls"`
	WebDistinct         int                `json:"webDistinct"`
	WebUnresolved       int                `json:"webUnresolved"`
	RoutesByState       map[RouteState]int `json:"routesByState"`
	SpecNotRegistered   int                `json:"specNotRegistered"`
	RegisteredNotInSpec int                `json:"registeredNotInSpec"`
	WebUnmatched        int                `json:"webUnmatched"`
	NoUIStale           int                `json:"noUIStale"`
	NoUICalled          int                `json:"noUICalled"`
}

// Result 对账结果
type Result struct {
	Counts Counts `json:"counts"`
	// Routes 全部已注册路由及其状态
	Routes              []RouteStatus   `json:"routes"`
	SpecNotRegistered   []SpecOp        `json:"specNotRegistered"`
	RegisteredNotInSpec []RouteStatus   `json:"registeredNotInSpec"`
	WebUnmatched        []UnmatchedCall `json:"webUnmatched"`
	WebUnresolved       []WebUnresolved `json:"webUnresolved"`
	// NoUIStale 名单里有、路由表里已没有（路由下线时名单没跟着删）
	NoUIStale []NoUIEntry `json:"noUIStale"`
	// NoUICalled 名单里有、前端却在调（名单写错，或该从名单里拿掉）
	NoUICalled []RouteStatus `json:"noUICalled"`
}

type callMatch struct {
	call      WebCall
	ambiguous bool
}

// Reconcile 路由表、规格、前端调用三份清单对账；noUI 为「不需要界面」名单（方法 + 路径 → 原因）
func Reconcile(routes []Route, spec []SpecOp, web WebCalls, noUI map[string]string) Result {
	specByKey := map[string]SpecOp{}
	for _, op := range spec {
		specByKey[routeKey(op.Method, op.Path)] = op
	}
	routeKeys := map[string]bool{}
	for _, r := range routes {
		routeKeys[routeKey(r.Method, r.Path)] = true
	}

	matches := map[string][]callMatch{}
	res := Result{
		SpecNotRegistered:   []SpecOp{},
		RegisteredNotInSpec: []RouteStatus{},
		WebUnmatched:        []UnmatchedCall{},
		WebUnresolved:       append([]WebUnresolved{}, web.Unresolved...),
		NoUIStale:           []NoUIEntry{},
		NoUICalled:          []RouteStatus{},
	}
	distinct := map[string]bool{}
	for _, c := range web.Calls {
		distinct[routeKey(c.Method, c.Path)] = true
		top := bestRoutes(c, routes)
		if len(top) == 0 {
			res.WebUnmatched = append(res.WebUnmatched, unmatched(c, routes))
			continue
		}
		for _, r := range top {
			k := routeKey(r.Method, r.Path)
			matches[k] = append(matches[k], callMatch{call: c, ambiguous: len(top) > 1})
		}
	}

	for _, r := range routes {
		k := routeKey(r.Method, r.Path)
		op, inSpec := specByKey[k]
		st := RouteStatus{Method: r.Method, Path: r.Path, Permission: r.Permission, Audited: r.Audited, InSpec: inSpec, Summary: op.Summary}
		st.State = stateOf(matches[k])
		st.CalledBy = callRefs(matches[k])
		if reason, ok := noUI[k]; ok {
			st.NoUIReason = reason
			if len(matches[k]) > 0 {
				res.NoUICalled = append(res.NoUICalled, st)
			}
			st.State = StateNoUI
		}
		res.Routes = append(res.Routes, st)
		if !inSpec {
			res.RegisteredNotInSpec = append(res.RegisteredNotInSpec, st)
		}
	}
	for _, op := range spec {
		if !routeKeys[routeKey(op.Method, op.Path)] {
			res.SpecNotRegistered = append(res.SpecNotRegistered, op)
		}
	}
	for k, reason := range noUI {
		if !routeKeys[k] {
			res.NoUIStale = append(res.NoUIStale, NoUIEntry{Key: k, Reason: reason})
		}
	}

	sortRouteStatuses(res.Routes)
	sortRouteStatuses(res.RegisteredNotInSpec)
	sortRouteStatuses(res.NoUICalled)
	sort.Slice(res.NoUIStale, func(i, j int) bool { return res.NoUIStale[i].Key < res.NoUIStale[j].Key })
	sort.Slice(res.WebUnmatched, func(i, j int) bool {
		a, b := res.WebUnmatched[i], res.WebUnmatched[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Method < b.Method
	})

	res.Counts = Counts{
		Routes:              len(routes),
		SpecOperations:      len(spec),
		WebCalls:            len(web.Calls),
		WebDistinct:         len(distinct),
		WebUnresolved:       len(web.Unresolved),
		RoutesByState:       map[RouteState]int{},
		SpecNotRegistered:   len(res.SpecNotRegistered),
		RegisteredNotInSpec: len(res.RegisteredNotInSpec),
		WebUnmatched:        len(res.WebUnmatched),
		NoUIStale:           len(res.NoUIStale),
		NoUICalled:          len(res.NoUICalled),
	}
	for _, s := range routeStateOrder {
		res.Counts.RoutesByState[s] = 0
	}
	for _, r := range res.Routes {
		res.Counts.RoutesByState[r.State]++
	}
	return res
}

// bestRoutes 这处调用对得最准的路由（方法未知时不看方法）；并列的都算
func bestRoutes(c WebCall, routes []Route) []Route {
	best := -1
	var top []Route
	for _, r := range routes {
		if c.Method != "" && r.Method != c.Method {
			continue
		}
		s, ok := matchScore(c.Path, r.Path)
		switch {
		case !ok:
		case s > best:
			best, top = s, []Route{r}
		case s == best:
			top = append(top, r)
		}
	}
	return top
}

// unmatched 对不上的调用：路径对得上别的方法时记为方法不对
func unmatched(c WebCall, routes []Route) UnmatchedCall {
	u := UnmatchedCall{WebCall: c, Reason: UnmatchNoRoute}
	seen := map[string]bool{}
	for _, r := range routes {
		if _, ok := matchScore(c.Path, r.Path); ok && !seen[r.Method] {
			seen[r.Method] = true
			u.RouteMethods = append(u.RouteMethods, r.Method)
		}
	}
	if len(u.RouteMethods) > 0 {
		u.Reason = UnmatchMethod
		sort.Strings(u.RouteMethods)
	}
	return u
}

// stateOf 按对上的调用里最确定的一种定状态
func stateOf(ms []callMatch) RouteState {
	state := StateNotCalled
	rank := map[RouteState]int{StateNotCalled: 0, StateCalledPathOnly: 1, StateCalledAmbiguous: 2, StateCalledUnreachable: 3, StateCalled: 4}
	for _, m := range ms {
		s := StateCalledPathOnly
		switch {
		case m.call.Method == "":
		case m.ambiguous:
			s = StateCalledAmbiguous
		case !m.call.Reachable:
			s = StateCalledUnreachable
		default:
			s = StateCalled
		}
		if rank[s] > rank[state] {
			state = s
		}
	}
	return state
}

func callRefs(ms []callMatch) []CallRef {
	var refs []CallRef
	seen := map[CallRef]bool{}
	for _, m := range ms {
		ref := CallRef{File: m.call.File, Line: m.call.Line}
		if !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	return refs
}

func sortRouteStatuses(s []RouteStatus) {
	sort.Slice(s, func(i, j int) bool {
		if s[i].Path != s[j].Path {
			return s[i].Path < s[j].Path
		}
		return s[i].Method < s[j].Method
	})
}
