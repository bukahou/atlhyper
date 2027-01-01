package investigation

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

// one_cause_context.go 一个原因弄坏一片的几种，写给模型看：为什么合成一件、各起什么时候坏、各自什么样

// maxOneCauseEntries 最多逐条列几起，其余写共几起
const maxOneCauseEntries = 25

// describeOneCauseGroup 「归成一组的几起事件」一节：同一分钟一起坏的、共同的入口、共同的数据库或外部地址
func describeOneCauseGroup(inc *database.AIOpsIncident, rows []*database.AIOpsIncident, kind string) string {
	var b strings.Builder
	shared, alike := cogroup.SharedOf(ruleOfRows(rows)), alikeRows(rows)
	switch {
	case kind == model.CoGroupKindEntry && shared != nil:
		fmt.Fprintf(&b, "从外面进来都要经过的组件 %s 坏了，同一时刻经过它的入口从外面打不开，合成一件（一共 %d 起，各入口背后的服务本身没有看出坏）：\n",
			aiops.DescribeEntity(aiops.EntityKey(shared.Namespace, shared.Kind, shared.Name)), len(rows))
	case kind == model.CoGroupKindDependency && shared != nil:
		fmt.Fprintf(&b, "下面 %d 起同一刻变坏，调用一侧的记录里多出来的时间或失败都在%s上，而它平时不是这样；它自己没有单独的检测，合成一件：\n", len(rows), sharedText(shared))
	default:
		fmt.Fprintf(&b, "下面 %d 起本来互不相干（依赖关系连不上，检测也不是同一种），却在同一分钟一起坏了，平时很少这样，合成一件：", len(rows))
		if alike {
			b.WriteString("多半是同一个原因，但源头还不知道。\n")
		} else {
			b.WriteString("各处的毛病不一样，可能是同一个原因，也可能只是碰巧赶在一起，源头还不知道。\n")
		}
		if shared != nil {
			fmt.Fprintf(&b, "看得出的共同点：它们%s（只是共同点，不是结论）。\n", sharedText(shared))
		}
	}
	for i, row := range rows {
		if i == maxOneCauseEntries {
			fmt.Fprintf(&b, "- 另外 %d 起没有逐条列\n", len(rows)-i)
			break
		}
		fmt.Fprintf(&b, "- %s：%s，%s，从 %s 起，%s\n", row.ID, aiops.DescribeEntity(row.Subject), aiops.SeverityLabel(row.Severity), stamp(row.StartedAt), howBroken(row))
	}
	switch {
	case inc.ID != inc.CoGroupID:
		fmt.Fprintf(&b, "这一件的代表是 %s（自动调查在它那里）；这一次请同样先看它们共同的原因。", inc.CoGroupID)
	case kind == model.CoGroupKindEntry:
		b.WriteString("这一起是那个组件自己的，代表整件：只自动调查这一次。请查它为什么坏（自己的发布与配置、所在节点、它连的外面），不要逐个去查各入口背后的服务。")
	case kind == model.CoGroupKindDependency:
		b.WriteString("这一起代表整件：只自动调查这一次。请先看那一处为什么变慢或失败（它自己的负载、锁、连接数、网络），再看有没有哪个调用方把它拖垮；不要逐个去查各调用方自己的代码。")
	case !alike:
		b.WriteString("这一起代表整件：只自动调查这一次。各处的毛病不一样，请逐处核对它自己为什么坏（自己的日志、资源、配置、发布、所在节点），再看有没有一个原因能同时解释：" +
			"能解释哪几处、凭什么，逐处写明；不许只查了代表这一处就下「都是它带的」的结论，也不许反过来把代表的毛病当成被别处带的。没有核对过的那几处写明没有核对。")
	default:
		b.WriteString("这一起代表整件：只自动调查这一次。请找能同时解释这几起的原因（出口网络或路由、DNS、共用的数据库或外部服务、共用的节点、存储、证书、配置），" +
			"对着各起坏的先后与样子核对；解释不了其中哪一起就写明，说不出共同的原因就写还不知道，不要拿其中一起的样子当成全部的原因。")
	}
	return b.String()
}

// alikeRows 各处是不是同一类毛病；跟着来的错误日志不算
func alikeRows(rows []*database.AIOpsIncident) bool {
	var troubles []aiops.Trouble
	for _, row := range rows {
		if r := aiops.ParseHappenedRecord(row.HappenedJSON); !aiops.IsClusterLogs(row.Subject) {
			troubles = append(troubles, aiops.TroubleOf(cmp.Or(r.Worst, r.Latest)))
		}
	}
	return aiops.AlikeTroubles(troubles)
}

func ruleOfRows(rows []*database.AIOpsIncident) string {
	rules := make([]string, len(rows))
	for i, row := range rows {
		rules[i] = row.CoGroupRule
	}
	return cogroup.OneCauseRuleOf(rules)
}

// sharedText 共同的那一处写成话：「都调用数据库 mysql:shop」
func sharedText(s *aiops.SharedObject) string {
	name := s.Title()
	if s.Source {
		return map[string]string{aiops.SharedDatabase: "数据库 ", aiops.SharedExternal: "集群外面的地址 "}[s.Kind] + name
	}
	return wording.Fill(wording.Of(wording.Default).OneCause.Shared[s.Kind], "name", name)
}

// howBroken 这一起坏成什么样；没有记下的写「没有记下出了什么事」
func howBroken(row *database.AIOpsIncident) string {
	r := aiops.ParseHappenedRecord(row.HappenedJSON)
	h := cmp.Or(r.Worst, r.Latest)
	if h == nil {
		return "没有记下出了什么事"
	}
	var parts []string
	switch what := aiops.WhatOf(h); {
	case what != nil && what.Kind == aiops.WhatMemoryKilled:
		killed := fmt.Sprintf("容器 %s 内存到了上限 %s 被系统终止", what.Memory.Container, what.Memory.Limit)
		if what.Memory.Limit == "" {
			killed = fmt.Sprintf("容器 %s 没设内存上限，节点的内存不够，被系统终止", what.Memory.Container)
		}
		if what.Memory.Restarts > 1 {
			killed += fmt.Sprintf("，一共重启过 %d 次", what.Memory.Restarts)
		}
		parts = append(parts, killed)
	case h.Detector != nil:
		parts = append(parts, model.DetectorLabel(h.Detector.Key)+"："+h.Detector.Target)
	case h.Problem != nil:
		parts = append(parts, aiops.ProblemLabelIn(wording.Of(wording.Default), h.Problem.Signal, h.Problem.Reason))
	}
	if s := h.Serving; s != nil && s.Available < s.Desired {
		parts = append(parts, fmt.Sprintf("%d 个副本断了 %d 个", s.Desired, s.Desired-s.Available))
	}
	if row.DurationS > 0 && !incident.StillOpen(row) {
		parts = append(parts, fmt.Sprintf("已经好了，坏了 %s", minutesText(time.Duration(row.DurationS)*time.Second)))
	}
	if len(parts) == 0 {
		return "没有记下出了什么事"
	}
	return strings.Join(parts, "，")
}

// describeBlamed 这一起多出来的时间或失败都花在哪一处：调用一侧记的平时与现在，看得到几个调用方；看不出为空串
func describeBlamed(inc *database.AIOpsIncident) string {
	b := incident.BlamedOf(inc)
	if b == nil {
		return ""
	}
	where := sharedText(b.Shared())
	var t strings.Builder
	if b.Failing {
		fmt.Fprintf(&t, "这一起多出来的失败大半出在%s上：调它平时 %.1f%% 失败，出事之后 %.1f%%", where, b.UsualErrorPct, b.NowErrorPct)
	} else {
		fmt.Fprintf(&t, "这一起多出来的时间大半花在%s上：调它一次平时 %.1f 毫秒，出事之后 %.1f 毫秒", where, b.UsualMs, b.NowMs)
	}
	if b.SharePct > 0 {
		fmt.Fprintf(&t, "，占多出来的 %d%%", b.SharePct)
	}
	if b.OnlyCaller() {
		t.WriteString("。只看得到这一个服务在调它：可能是那一处出了问题，也可能是这个服务自己的查询或调用方式，请两边都核对，不要只凭这一条就断定是那一处。")
	} else {
		fmt.Fprintf(&t, "。看得到 %d 个服务在调它，其中 %d 个这时候一起变坏，多半是那一处自己的问题。", b.Callers, b.Worse)
	}
	t.WriteString("那一处自己没有单独的检测与链路，这些数是调用它的一侧记的。")
	return t.String()
}
