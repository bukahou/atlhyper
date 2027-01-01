// atlhyper_master_v2/aiops/enricher/report_handling.go
// 交报告工具说明里「写进 change 的改动会怎样」那一段：按档位的处理方式（model.HandlingAt，方案服务也按它）
// 与改动能不能改回去（PlanChange.Reversible）渲染，⛔ 不手写一份
package investigation

import (
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
)

// autonomyWords 档位给模型的叫法
var autonomyWords = map[int]string{
	model.AutonomyWatch:       "只看",
	model.AutonomyInvestigate: "调查",
	model.AutonomyPropose:     "批准后动手",
	model.AutonomyAct:         "自己动手",
}

// 几句的固定开头（测试按它找句子）
const (
	autoMarker         = "能不等批准的只有"
	reversibleMarker   = "没达标时改回执行前的样子"
	irreversibleMarker = "做了就改不回去"
)

// handlingPhrase 一种处理方式的说法
func handlingPhrase(h model.AutonomyHandling) string {
	switch {
	case h.AutoExecute:
		return "管理员白名单里的改动可能不等人批准直接执行，其余建成待批准的方案"
	case h.Propose:
		return "建成待批准的方案，人批准后才执行"
	default:
		return "只留在报告里，不建方案、不执行"
	}
}

// reportChangeHandling 写进 change 的改动会怎样。与现在是哪一档无关、逐字稳定（工具清单在提示词缓存里）
func reportChangeHandling() string {
	var b strings.Builder
	b.WriteString("写进 change 的改动怎么处理取决于管理员设的档位：")
	// 处理方式相同的相邻档位并成一句
	for i := 0; i < len(model.AutonomyLevels); {
		h := model.HandlingAt(model.AutonomyLevels[i])
		j := i
		var words []string
		for ; j < len(model.AutonomyLevels) && model.HandlingAt(model.AutonomyLevels[j]) == h; j++ {
			words = append(words, "「"+autonomyWords[model.AutonomyLevels[j]]+"」")
		}
		b.WriteString(strings.Join(words, "") + "档" + handlingPhrase(h) + "；")
		i = j
	}
	var auto, back, once []string
	for _, k := range model.ReportChangeKinds {
		label := model.PlanChangeLabel(k)
		if slices.Contains(model.AutonomyChanges, k) {
			auto = append(auto, label)
		}
		if (model.PlanChange{Kind: k}).Reversible() {
			back = append(back, label)
		} else {
			once = append(once, label)
		}
	}
	b.WriteString(autoMarker + strings.Join(auto, "、") + "。")
	b.WriteString("执行后观察：" + strings.Join(back, "、") + reversibleMarker + "（改的项执行前没设值时改不回去）")
	if len(once) > 0 {
		b.WriteString("；" + strings.Join(once, "、") + irreversibleMarker + "，只能观察")
	}
	b.WriteString("。")
	return b.String()
}
