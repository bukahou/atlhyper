// atlhyper_master_v2/notifier/pipeline/told_by_other.go
// 「由别人替它说」什么时候成立：替它说的那一条真的发出去过（或正要发），并且那时它已经坏成现在这样。做不到就自己说
package pipeline

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// worsened 它自己坏到现在这样的时刻。没记过的（加这一项之前落库的）按开始时刻
func (s *alertState) worsened() time.Time { return firstSet(s.worsenedAt, s.alert.StartsAt) }

// tellsFor teller 这一条能不能替 state 说。teller 说过之后 state 才变坏的，两种不能：隔了 aiops.RootLongBefore 以上
// （收到的人不知道又坏了一个）；比 teller 那时说的还重（看那一条的人想不到）。重复提醒说的是老事，不算又说了一次。
// state 自己说过的，只看 teller 第一次说的时刻：teller 之后再说几次，它照样接着自己说，不然它的恢复没人说
func (p *AlertPipeline) tellsFor(teller, state *alertState) bool {
	if !teller.announced() {
		return true
	}
	told := firstSet(teller.changeToldAt, teller.alert.StartsAt)
	if state.announced() {
		told = firstSet(teller.firstToldAt, teller.alert.StartsAt)
	}
	worsened := state.worsened()
	if worsened.After(told) && state.alert.Severity.Rank() > teller.lastNotifiedSeverity.Rank() {
		return false
	}
	return worsened.Sub(told) < aiops.RootLongBefore
}

func firstSet(at, otherwise time.Time) time.Time {
	if at.IsZero() {
		return otherwise
	}
	return at
}
