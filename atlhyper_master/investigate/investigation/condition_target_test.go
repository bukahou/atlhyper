package investigation

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 调用别人出的错，分析的权限没有 traces.read 时不写被调的路径（与错误页同一条规则）
func TestConditionTargetHidesCallPathWithoutTraces(t *testing.T) {
	v := model.ConditionTargetOfError("0123456789abcdef", &model.ErrorGroupBrief{Fingerprint: "0123456789abcdef", Service: "gw", Namespace: "shop",
		Operation: "POST /history.v1.HistoryService/GetProgress", Call: true})
	text := describeConditionTarget(v.ForReader(false))
	if strings.Contains(text, "GetProgress") || !strings.Contains(text, "调用别人") {
		t.Errorf("被调的路径要隐去：%s", text)
	}
	if !strings.Contains(describeConditionTarget(v.ForReader(true)), "GetProgress") {
		t.Errorf("有权限时写出被调的路径")
	}
}
