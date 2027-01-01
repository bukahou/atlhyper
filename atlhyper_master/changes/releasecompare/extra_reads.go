package releasecompare

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// extra_reads.go 判一次发布时，要用才看的几样

// extraReads 至少多久才判（0 = VerdictMinDuration）；要用时才查的两段：发布前最后几分钟、换完之后；asUsual 看着变差的这一段，是不是平时就会这样（不查 ClickHouse；nil = 不看）
type extraReads struct {
	least           time.Duration
	lately, settled func() (*model.ReleaseWindow, error)
	asUsual         func(m verdictMetric, w *model.ReleaseWindow, high float64) usualReason
	gone            goneReads
}

// usualReason 高过上沿、可是平时就会这样：前几天这个时候都这样，或只因为慢的（失败多的）接口用得多了
type usualReason struct{ daily, mix bool }

func (r usualReason) any() bool { return r.daily || r.mix }

// readExtra 前后有一边高过平时时查发布前最后几分钟；整个发布后看着变差时（或先看的那一次说只在换版时变差过）再查换完之后那一段。
// 平常的发布都不查
func readExtra(c *model.ReleaseCompare, first *model.ReleaseVerdict, known func(verdictMetric) (float64, bool), read extraReads) error {
	some := func(is func(m verdictMetric, high float64) bool) bool {
		return slices.ContainsFunc(verdictMetrics, func(m verdictMetric) bool {
			high, ok := known(m)
			return ok && is(m, high)
		})
	}
	var err error
	if c.Lately == nil && enoughRequests(c.Before) && some(func(m verdictMetric, high float64) bool { return m.value(c.After) > high || m.value(c.Before) > high }) {
		if c.Lately, err = read.lately(); err != nil {
			return err
		}
	}
	if some(func(m verdictMetric, high float64) bool { return m.looksWorse(c, c.After, high) || blipped(first, m) }) {
		if c.Settled, err = read.settled(); err != nil {
			return err
		}
		c.Switching = switchingOf(c.After, c.Settled)
	}
	return nil
}
