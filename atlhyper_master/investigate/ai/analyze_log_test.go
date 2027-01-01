package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/common/logger"
)

// 交报告被退回：每一处进日志（哪个字段、交的是什么值、为什么不行）；正文类字段不带原文，schema 的说明（库的原文会带上交的值）不进日志
func TestLogFinishRejected_RecordsFieldValueReason(t *testing.T) {
	var buf bytes.Buffer
	logger.Init(logger.Config{Format: "json", Output: &buf})
	t.Cleanup(func() { logger.Init(logger.Config{}) })

	body := "SECRET-ROOT-CAUSE-PARAGRAPH"
	logFinishRejected("inc-1", "submit_report", &toolkit.ParamIssuesError{Issues: []toolkit.ParamIssue{
		{Field: "confirmed[0].basis", Category: toolkit.IssueTooLong, Section: "confirmed", Detail: "超过 500 字（有 734 字）"},
		{Field: "proposals[0].change.limits.memory", Category: toolkit.IssueInvalidValue, Section: "change", Value: "64MiB", Detail: `写成 "64MiB"，不是 K8s 的数量写法；K8s 的写法是 64Mi`},
	}})
	logFinishRejected("inc-1", "submit_report", fmt.Errorf("%w：type: map[basis:%s] has type \"object\", want \"string\"", toolkit.ErrInvalidParams, body))

	var lines []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		lines = append(lines, m)
	}
	var change map[string]any
	for _, m := range lines {
		if m["field"] == "proposals[0].change.limits.memory" {
			change = m
		}
	}
	if change == nil || change["value"] != "64MiB" || !strings.Contains(fmt.Sprint(change["reason"]), "K8s 的写法是 64Mi") || change["category"] != "invalid_value" || change["incident"] != "inc-1" {
		t.Errorf("改动那一处：%v（全部：%s）", change, buf.String())
	}
	for _, m := range lines {
		if m["field"] == "confirmed[0].basis" && (m["value"] != nil || !strings.Contains(fmt.Sprint(m["reason"]), "734")) {
			t.Errorf("正文类字段只记字数、不带值：%v", m)
		}
	}
	if strings.Contains(buf.String(), body) {
		t.Errorf("schema 的说明不进日志：%s", buf.String())
	}
}
