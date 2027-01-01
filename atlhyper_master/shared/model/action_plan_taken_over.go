package model

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// PlanTakenOver 对象被谁、在什么时候接管了（定义在 aiops：事件时间线里方案那几条也带它）
type PlanTakenOver = aiops.PlanTakenOver

// 接管的几种（PlanTakenOver.Kind）
const (
	PlanTakenByWriter   = "writer"   // 别的客户端改过同一个字段（By = managedFields 里的管理者名，At = 它写的时刻）
	PlanTakenByCommand  = "command"  // AtlHyper 另一条指令改过同一个字段（By = 指令号，At = 指令建立的时刻）
	PlanTakenByReplaced = "replaced" // 对象被删掉、又建了同名的（At = 新对象的创建时刻）
	PlanTakenByHPA      = "hpa"      // 归这个 HPA 管（By = HPA 名）
	PlanTakenByArgo     = "argo"     // 归这个 Argo 应用管，开了自动同步或自动纠偏（By = 应用名）
	// PlanTakenByArgoUnknown 归这个 Argo 应用管，但读不到、读到的不是最新的、或分不清是哪一个应用：同步策略认不准，按归它管
	PlanTakenByArgoUnknown = "argo_unknown"
)

// PlanTakenKinds 全部几种（规格的枚举与它一致）
var PlanTakenKinds = []string{PlanTakenByWriter, PlanTakenByCommand, PlanTakenByReplaced, PlanTakenByHPA, PlanTakenByArgo, PlanTakenByArgoUnknown}

// PlanTakenOverText 写成一句（给模型看）；at 是已写成当地时刻的 At，不知道时为空串。nil 为空串
func PlanTakenOverText(t *PlanTakenOver, at string) string {
	return PlanTakenOverTextIn(wording.Of(wording.Default), t, at)
}

// PlanTakenOverTextIn 同 PlanTakenOverText，用一种语言写（通知）
func PlanTakenOverTextIn(c *wording.Copy, t *PlanTakenOver, at string) string {
	if t == nil {
		return ""
	}
	text, ok := c.Words.PlanTakenOver[t.Kind]
	if !ok {
		return c.Words.PlanTakenOverElse
	}
	when := ""
	if at != "" {
		when = wording.Fill(c.Words.PlanTakenOverWhen, "at", at)
	}
	return wording.Fill(text, "by", t.By, "when", when)
}
