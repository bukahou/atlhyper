package telemetry

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/hosthealth"
	"AtlHyper/atlhyper_master/shared/model"
)

// 造的盘都读得到、没有要点名的：不会让量开销的那几份多出事件
func TestHostHealth_NothingWrong(t *testing.T) {
	at := time.Date(2026, 12, 31, 3, 20, 0, 0, time.UTC)
	for i := range usbEvery + 1 {
		nm := nodeMetrics(i, at)
		got := (*hosthealth.Book)(nil).View("", &nm, nil, false)
		if got.Reader.State != model.HealthReaderOK || got.Tone != model.ToneOK || got.Worst != nil || len(got.Disks) < 3 {
			t.Errorf("第 %d 台：%+v", i, got)
		}
		for _, d := range got.Disks {
			if (d.ReadAt == nil) != (d.Unread != "") || d.PowerOnHours != nil && *d.PowerOnHours <= 0 {
				t.Errorf("第 %d 台的 %s：%+v", i, d.Device, d)
			}
		}
	}
}
