package alert

import "AtlHyper/atlhyper_master/shared/aiops"

// What 这一条说的是出了什么事，给送达记录的标题用：与事件列表、事件页同一种结构，页面按自己的语言写成同一句。
// 不是事件的、一组合成的（标题另有说法）、说不出的为 nil
func (a *Alert) What() *aiops.IncidentWhat {
	f := a.SummaryFacts
	if a.Source != SourceIncident || a.Details[DetailCoGroupCheck] != "" || f == nil {
		return nil
	}
	if f.Code == SummaryReoccurring && f.Inner != nil {
		f = f.Inner
	}
	at := f.At
	if at.IsZero() && a.EndsAt != nil {
		at = *a.EndsAt // 说恢复的那几句不带时刻
	}
	return aiops.WhatTold(&aiops.Happened{At: at, Problem: f.Problem, MemoryKill: f.MemoryKill, Condition: f.Condition, Detector: f.Detector,
		Serving: f.Serving, Behind: f.Behind, Raised: f.Code == SummarySeverityRaised})
}
