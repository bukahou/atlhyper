package aiops

import (
	"time"

	"AtlHyper/atlhyper_master/shared/wording"
)

// MetricNoPods 工作负载要几个副本、却一个 Pod 都没有的指标名（归到 SignalWorkloadUnavailable，不可用 100%）
const MetricNoPods = "no_pods"

// NoPods 要几个副本、却一个 Pod 都没有：通知按它写
type NoPods struct {
	Desired int
	Since   time.Time
	// Refused K8s 说了控制器建不出 Pod（配额用完、准入拒绝等）；没说的不知道为什么
	Refused bool
}

// Words 给人看的一句
func (n NoPods) Words() string { return n.WordsIn(wording.Of(wording.Default)) }

// WordsIn 同 Words，用一种语言写
func (n NoPods) WordsIn(c *wording.Copy) string {
	why := c.NoPods.Unknown
	if n.Refused {
		why = c.NoPods.Refused
	}
	return wording.Fill(c.NoPods.None, "n", n.Desired, "why", why)
}
