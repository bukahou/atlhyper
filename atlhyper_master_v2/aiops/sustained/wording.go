package sustained

import (
	"fmt"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
)

var reasonOfKind = [kindCount]string{aiops.ReasonAboveUsual, aiops.ReasonAboveUsual, aiops.ReasonFewRequests, aiops.ReasonAboveUsual}

var unitOfKind = [kindCount]aiops.UsualUnit{aiops.UsualPercent, aiops.UsualMs, aiops.UsualPerMinute, aiops.UsualPer5Min}

// describe 原因码、给人看的一句与给模型的一句
func describe(f *Finding) {
	f.Reason = reasonOfKind[f.Kind]
	if f.Kind == KindRequests && f.Usual.Now != nil && *f.Usual.Now == 0 {
		f.Reason = aiops.ReasonNoRequests
	}
	f.Detail = fmt.Sprintf("%s；从 %s UTC 起一直没好", f.Usual.Words(), f.Since.UTC().Format("15:04"))
	f.ModelDetail = fmt.Sprintf("%s（现在的数取最近 %d 分钟以内的；平时的数取自按整点小时的统计）", f.Detail, int(apm.SnapshotWindow.Minutes()))
	if f.Usual.OnlyOperation {
		f.ModelDetail += "；慢的只是这一个接口：上面几个数都是它的，和它自己平时比，整个服务的 P95 没过线"
	} else if op := f.Usual.Operation; op != nil {
		unit := map[aiops.UsualUnit]string{aiops.UsualMs: "P95 %.0f 毫秒", aiops.UsualPercent: "错误率 %.1f%%"}[f.Usual.Unit]
		usual := "没见过这个接口"
		if op.Seldom > 0 {
			usual = fmt.Sprintf("很少用，之前只来过 %d 次", op.Seldom)
		}
		if op.Usual != nil {
			usual = fmt.Sprintf(unit, *op.Usual)
		}
		f.ModelDetail += fmt.Sprintf("；主要是接口 %s 比自己平时差：占请求的 %.0f%%，现在 "+unit+"，它自己平时 %s", op.Name, op.SharePercent, op.Now, usual)
	}
}

// finding 一段写成要报的样子
func (t *track) finding(kind Kind, e *episode) Finding {
	f := Finding{Service: t.key, Entity: t.entity, Kind: kind, Since: e.begun(), Held: e.held || e.easing, Risk: riskFloor, Usual: e.last.usual, OwnFault: e.ownFault, ByMinute: t.watches[watchKey(kind.Metric())] != nil || e.last.usual.OnlyOperation}
	if len(t.ring) > 0 {
		f.P99Ms = t.ring[len(t.ring)-1].p99
	}
	if e.last.ok {
		f.Risk = min(riskTop, riskFloor+(riskTop-riskFloor)*max(e.last.times-1, 0)/3)
	}
	f.Usual.Unit, f.Usual.Since = unitOfKind[kind], e.begun() // 重启后还没重新判过的没有数，只说从什么时候起
	if f.Many = kind == KindErrors && f.Usual.Now != nil && *f.Usual.Now >= ManyErrorsPercent; f.Many {
		f.Risk = riskHigh
	}
	if e.last.failing != nil {
		f.Usual.Now = e.last.failing
	}
	describe(&f)
	return f
}
