// lately.go 按一段时间合计的读数（服务的错误率、P95、每秒请求数，一种错误的次数）：好了以后还要过一阵才降下来，
// 这一阵里不拿剩下的那些坏的来开事件
package alertcond

import (
	"math"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// never 比什么都久：这一轮不开
const never = time.Duration(math.MaxInt64)

// windowed 一个读数是按多长一段时间合计的
type windowed struct {
	covers time.Duration // 只是这一刻的为 0
	last   *float64      // 眼下这一两分钟自己的；说不出为 nil
}

// serviceReading 一个服务这一刻的读数；没有请求、不认得的指标 ok 为假
func serviceReading(row apm.APMService, at time.Time, metric string) (r reading, ok bool) {
	recent := aiops.RecentWindowOf(row, at)
	value, ok := serviceMetric(metric, row.RPS, 1-recent.ErrorRate, recent.P95Ms)
	if !ok {
		return reading{}, false
	}
	r = reading{entityKey: aiops.ServiceKey(row.Namespace, row.Name, row.Environment), kind: "service", namespace: row.Namespace, name: row.Name, value: value, windowed: windowed{covers: recent.Covers}}
	if metric == "service.rps" {
		r.covers = apm.SnapshotWindow
	} else if last := recent.Last; last != nil {
		now, _ := serviceMetric(metric, row.RPS, 1-last.ErrorRate, last.P95Ms)
		r.last = &now
	}
	return r, true
}

// calmedDown 过线的那几个，眼下都已经回到线内：过线的是前面坏的
func calmedDown(op string, threshold float64, breached []reading) bool {
	for _, r := range breached {
		if r.last == nil || model.ConditionBreached(op, *r.last, threshold) {
			return false
		}
	}
	return len(breached) > 0
}

// fromHost 并进的那一起怎样了。只在内存里
type fromHost struct {
	hostGone    bool      // 这一轮它已经不在进行
	hostEndedAt time.Time // 从它那里下来时它刚好；没有为零
}

// leave 并进去的那一起不再替它说：已经好了，或换了、变轻了
func (st *condState) leave(now time.Time) {
	st.phase, st.incidentID = phaseIdle, ""
	if st.hostGone {
		st.hostEndedAt = now
	}
}

// holdNow 这一轮要持续过线多久才开；过着线的只是前面坏的，不开
func (st *condState) holdNow(hold time.Duration, v verdict, now time.Time) time.Duration {
	if st.phase != phaseFiring && st.onlyBefore(v, now) {
		return never
	}
	return hold
}

// onlyBefore 过着线的只是前面坏的：眼下已经回到线内，或并进的那一起刚好、读数里它坏的那一段还没过去
func (st *condState) onlyBefore(v verdict, now time.Time) bool {
	return v.calmed || !st.hostEndedAt.IsZero() && now.Sub(st.hostEndedAt) < v.worst.covers
}
