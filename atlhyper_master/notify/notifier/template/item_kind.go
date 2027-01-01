package template

import (
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/wording"
)

// itemKindText 这一条的变化怎么说：人认作了新的平时的也是「结束」，但不是恢复；合成一件的又牵连进来几个，不是变重
func itemKindText(c *wording.Copy, item *Item) string {
	if facts := item.Alert.SummaryFacts; item.Kind == alert.KindResolved && facts != nil && facts.Code == alert.SummaryNewUsual {
		return KindText(c, alert.Kind(alert.SummaryNewUsual))
	}
	if item.Kind == alert.KindEscalated && item.Alert.SummaryFacts.NewlyJoined() {
		return KindText(c, "joined")
	}
	return KindText(c, item.Kind)
}

// KindText 变化的说法；没登记的照原码
func KindText(c *wording.Copy, kind alert.Kind) string {
	if text, ok := c.Message.Kinds[string(kind)]; ok {
		return text
	}
	return string(kind)
}

// SeverityText 严重度的中文说法（给模型看的策略说明用）
func SeverityText(severity alert.Severity) string {
	return severityText(wording.Of(wording.Default), severity)
}

func severityText(c *wording.Copy, severity alert.Severity) string {
	if text, ok := c.Words.Severities[string(severity)]; ok {
		return text
	}
	return string(severity)
}
