package investigation

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/untrusted/untrustedtest"
	"AtlHyper/atlhyper_master/store/database"
)

// K8s 事件的消息里写了什么都只占一行：不会看起来像多出来的一条事件或一节材料
func TestEventMessages_StayOnOneLine(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	plain := evRow("Pod", "shop", "web-1", "BackOff", at, at, 1)
	plain.Message = "restarting"
	want := strings.Count(renderEvents([]*database.ClusterEvent{plain}, 1, false, time.UTC), "\n")
	for _, sample := range untrustedtest.Samples() {
		ev := evRow("Pod", "shop", "web-1", "BackOff", at, at, 1)
		ev.Message = sample.Text
		got := renderEvents([]*database.ClusterEvent{ev}, 1, false, time.UTC)
		if strings.Count(got, "\n") != want || untrustedtest.Raw(got) != "" {
			t.Errorf("%s：\n%s", sample.Name, got)
		}
	}
}
