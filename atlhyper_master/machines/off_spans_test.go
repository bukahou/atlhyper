package machines

import (
	"context"
	"log/slog"
	"testing"

	"AtlHyper/common/logger/loggertest"
)

// 看的人切走了页面、读库被取消：照样当成还不知道、下一次再读，日志不算出错
func TestOffSpans_CallerLeft(t *testing.T) {
	r := newSilenceRig(t, "nas")
	logs, _ := loggertest.CaptureExport(t)
	gone, leave := context.WithCancel(t.Context())
	leave()
	if off, _ := r.s.OffSpans(gone, r.ids["nas"]); off != nil {
		t.Errorf("没读成时不说「没有过」：%v", off)
	}
	got := logs.Records()
	if len(got) != 1 || got[0].Level != slog.LevelInfo {
		t.Errorf("应只有一条、不算出错：%+v", got)
	}
	if off, _ := r.s.OffSpans(t.Context(), r.ids["nas"]); off == nil {
		t.Error("下一次应读得出")
	}
}
