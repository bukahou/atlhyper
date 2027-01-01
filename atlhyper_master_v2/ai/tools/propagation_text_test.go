package tools

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 给模型的传播路径：写依赖本身的风险分与评分算出来的净增加（0–100 的刻度，与风险分同一刻度），⛔ 不写依赖的分乘边权
func TestDescribeEntityRisk_PropagationShowsIncrease(t *testing.T) {
	detail := &aiops.EntityRiskDetail{
		EntityRisk: aiops.EntityRisk{EntityKey: "shop/service/checkout", RFinal: 0.04, RiskLevel: "healthy"},
		Propagation: []*aiops.PropagationPath{{From: "shop/pod/checkout-0", To: "shop/service/checkout", EdgeType: "selects",
			Contribution: 0.04, DependencyRisk: 1}},
	}
	out := describeEntityRisk(detail)
	if !strings.Contains(out, "的风险分 100，让") || !strings.Contains(out, "的风险分高了 4.0") {
		t.Errorf("传播路径的写法：\n%s", out)
	}
	if strings.Contains(out, "贡献 1.00") {
		t.Errorf("不能再给依赖的分乘边权：\n%s", out)
	}
}
