package sustained

import (
	"fmt"

	"AtlHyper/atlhyper_master_v2/aiops"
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
}
