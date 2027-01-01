package investigation

import (
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// clauseWith 说明里含 s 的那一句（按「；」「。」断句）；没有为空
func clauseWith(desc, s string) string {
	for _, c := range strings.FieldsFunc(desc, func(r rune) bool { return r == '；' || r == '。' }) {
		if strings.Contains(c, s) {
			return c
		}
	}
	return ""
}

// 交报告工具的说明：每一档对改动怎么处理与 model.HandlingAt 一致（方案服务也按它），能不能改回去与 PlanChange.Reversible 一致，
// 能不等批准的只有白名单允许、调查又能提的几种；说明与现在是哪一档无关，逐字稳定
func TestReportTool_DescriptionMatchesHandling(t *testing.T) {
	desc := newReportTool(&reportBox{}, "", nil, reportCode{}).Description()
	if strings.Contains(desc, "人批准后执行并观察，没达标自动改回去") {
		t.Error("不能对所有档位都说「人批准后执行、没达标自动改回」")
	}
	for _, lv := range model.AutonomyLevels {
		word := "「" + autonomyWords[lv] + "」"
		clause := clauseWith(desc, word)
		if clause == "" {
			t.Errorf("%d 档没写进说明：%s", lv, desc)
			continue
		}
		if want := handlingPhrase(model.HandlingAt(lv)); !strings.Contains(clause, want) {
			t.Errorf("%d 档的说法 %q 与处理方式不符，要含 %q", lv, clause, want)
		}
	}
	reversible, irreversible := clauseWith(desc, reversibleMarker), clauseWith(desc, irreversibleMarker)
	auto := clauseWith(desc, autoMarker)
	for _, k := range model.ReportChangeKinds {
		label := model.PlanChangeLabel(k)
		c := model.PlanChange{Kind: k}
		if c.Reversible() != strings.Contains(reversible, label) || c.Reversible() == strings.Contains(irreversible, label) {
			t.Errorf("%s：能不能改回去写错了（可改回 %v）\n可改回：%s\n改不回：%s", k, c.Reversible(), reversible, irreversible)
		}
		if slices.Contains(model.AutonomyChanges, k) != strings.Contains(auto, label) {
			t.Errorf("%s：能不能不等批准写错了：%s", k, auto)
		}
	}
	if again := newReportTool(&reportBox{}, "inc-2", nil, reportCode{}).Description(); again != desc {
		t.Error("说明要逐字稳定")
	}
}
