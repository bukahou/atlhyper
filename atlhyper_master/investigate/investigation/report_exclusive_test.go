package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// conflictReport 同一条判断（文字与依据都一样）同时放进证实了与排除了；keyed 为 true 时两条带同一个标识
func conflictReport(keyed bool) string {
	point := func(key string) string {
		p := `{"statement": "入口请求全部失败", "basis": "最近 5 分钟入口成功率为 0"`
		if keyed {
			p += `, "key": "` + key + `"`
		}
		return p + `}`
	}
	return `{"failureExtent": "none", "summary": "入口不可用", "causes": {"direct": {"statement": "shop/gateway 没有可用的 Pod", "entityKey": "", "confidence": 0.9}, "root": {"statement": "", "entityKey": "", "confidence": 0.2}, "gap": "不知道 Pod 为什么起不来"},
  "confirmed": [` + point("gateway-all-failing") + `], "ruledOut": [` + point("gateway-all-failing") + `], "open": [],
  "proposals": []}`
}

// 同一个判断不能既证实又排除：标识相同时退回后出现的那一处（按结构，⛔ 不比对正文）；没有标识的也收不下
func TestReportTool_SameJudgmentInTwoListsRejected(t *testing.T) {
	for _, keyed := range []bool{false, true} {
		box := &reportBox{}
		_, err := newReportTool(box, "", nil, reportCode{}).Call(context.Background(), "cluster-a", allowAll, []byte(conflictReport(keyed)))
		if !errors.Is(err, toolkit.ErrInvalidParams) || box.take() != nil {
			t.Errorf("keyed=%v：既证实又排除的报告不能收下，得到 %v", keyed, err)
			continue
		}
		if !keyed {
			continue
		}
		var hit *toolkit.ParamIssue
		for _, is := range toolkit.Issues(err) {
			if is.Field == "ruledOut[0].key" {
				is := is
				hit = &is
			}
		}
		if hit == nil || hit.Category != toolkit.IssueInvalidValue || hit.Section != SectionRuledOut || !strings.Contains(hit.Detail, "confirmed[0]") {
			t.Errorf("退回的一处要指到 ruledOut[0].key、说清与哪一条相同：%+v", toolkit.Issues(err))
		}
	}
}

// 标识不同的照收（同一对象在不同时间窗的不同结论各写一条）；同一栏里重复的标识也退回
func TestReportTool_DistinctKeysAccepted(t *testing.T) {
	raw := strings.Replace(conflictReport(true), `"ruledOut": [{"statement": "入口请求全部失败", "basis": "最近 5 分钟入口成功率为 0", "key": "gateway-all-failing"}]`,
		`"ruledOut": [{"statement": "一小时前入口请求没有失败", "basis": "一小时前成功率 100%", "key": "gateway-failing-earlier"}]`, 1)
	box := &reportBox{}
	if _, err := newReportTool(box, "", nil, reportCode{}).Call(context.Background(), "cluster-a", allowAll, []byte(raw)); err != nil || box.take() == nil {
		t.Fatalf("标识不同要收下：%v", err)
	}
	dup := `{"failureExtent": "none", "summary": "s", "causes": {"direct": {"statement": "r", "entityKey": "", "confidence": 0.9}, "root": {"statement": "s", "entityKey": "", "confidence": 0.8}, "gap": ""}, "confirmed": [
  {"statement": "a", "basis": "b", "key": "k1"}, {"statement": "c", "basis": "d", "key": "k1"}], "ruledOut": [], "open": [], "proposals": []}`
	if _, err := newReportTool(&reportBox{}, "", nil, reportCode{}).Call(context.Background(), "cluster-a", allowAll, []byte(dup)); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("同一栏里同一个标识写两条要退回：%v", err)
	}
}

// 以前存下的结论没有标识：读出来、再写出去与原来逐字一样（页面与 AI 工具读到的不变）
func TestInvestigationFindings_OldStoredWithoutKeyUnchanged(t *testing.T) {
	old := `{"summary":"s","rootCause":{"statement":"r","entityKey":"shop/pod/checkout-0"},"confirmed":[{"statement":"a","basis":"b"}],"ruledOut":[{"statement":"c","basis":"d","entityKey":"shop/deployment/checkout"}],"open":[],"confidence":0.7}`
	var f model.InvestigationFindings
	if err := json.Unmarshal([]byte(old), &f); err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(f)
	if err != nil || string(again) != old {
		t.Errorf("旧结论读回再写出变了：\n%s\n%s", old, again)
	}
}
