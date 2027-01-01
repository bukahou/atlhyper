// keeper.go 出事的那一段不当平时。
//
// 检测用的那一份（BaselineState）照旧边看边学：突然变坏的看得出来，慢慢地也会习惯，好了以后再慢慢回来。
// 给人看的「平时」、平时的范围、发布时记下的上沿，出事之后改用另外留着的一份（clean）：
//   - 事件开着时从真的坏起之前的那一份接着用，范围以内的照学，出了范围的不学
//   - 好了以后接着学正常的数，等检测用的那一份也回到这里，就不用再留
//   - 好了以后一直没回到范围以内：不是出事，是变成了新的样子，adoptAfter 之后按学到的算
package baseline

import (
	"math"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

const (
	// markEvery 平时每隔这么久记一份学到的样子；marksKept 最多留几份：看出来坏了，总比真的坏起晚几分钟到一个来小时
	markEvery = int64(10 * time.Minute / time.Second)
	marksKept = 8
	// adoptAfter 事件好了之后这么久还没回到平时的范围，就按新的样子算
	adoptAfter = int64(time.Hour / time.Second)
)

// usualMark 某一刻学到的平时
type usualMark struct {
	at            int64
	ema, variance float64
}

// covers 这个数还在平时的范围里
func (l usualMark) covers(metric string, value float64) bool {
	st := aiops.BaselineState{EMA: l.ema, Variance: l.variance}
	st.MetricName = metric
	r := aiops.UsualRangeOf(&st)
	return value <= r.High && (value >= r.Low || aiops.OnlyHigherIsWorse(metric))
}

// meets 检测用的那一份也回到这里了：范围的两端差不到半个范围
func (l usualMark) meets(state *aiops.BaselineState) bool {
	mine := aiops.BaselineState{EMA: l.ema, Variance: l.variance}
	mine.MetricName = state.MetricName
	a, b := aiops.UsualRangeOf(&mine), aiops.UsualRangeOf(state)
	near := (a.High - a.EMA) / 2
	return math.Abs(a.High-b.High) <= near && math.Abs(a.EMA-b.EMA) <= near
}

// absorb 学进一点（与 Detect 同一个算法）
func (l *usualMark) absorb(value float64, now int64) {
	diff := value - l.ema
	l.ema = aiops.DefaultAlpha*value + (1-aiops.DefaultAlpha)*l.ema
	l.variance = aiops.DefaultAlpha*diff*diff + (1-aiops.DefaultAlpha)*l.variance
	l.at = now
}

// keeper 一条基线留着的平时
type keeper struct {
	marks []usualMark // 没出事时隔一阵记一份，从早到晚
	clean *usualMark  // 出事之后留着的平时；没出事、或检测用的那一份已经回来了为 nil
	since int64       // 这一次从什么时候坏起
	// oddSince 没有事件开着、数却不在平时的范围里，从什么时候起
	oddSince int64
}

// before 学进 value 之前：troubled 说它所属的对象现在有没有开着的事件，since 是那一次真的坏起的时刻
func (k *keeper) before(state *aiops.BaselineState, value float64, troubled bool, since, now int64) {
	if state.Count <= int64(aiops.ColdStartMinCount) {
		*k = keeper{} // 平时什么样还没学出来
		return
	}
	if troubled && (k.clean == nil || since > k.since) {
		k.rollBack(state, since)
	}
	if k.clean != nil {
		inside := k.clean.covers(state.MetricName, value)
		if inside {
			k.clean.absorb(value, now)
		}
		switch {
		case troubled:
			k.oddSince = 0
			return
		case !inside:
			if k.oddSince == 0 {
				k.oddSince = now
			}
			if now-k.oddSince < adoptAfter {
				return
			}
			*k = keeper{}
		case k.clean.meets(state):
			*k = keeper{marks: k.marks}
		default:
			k.oddSince = 0
		}
	}
	if n := len(k.marks); n == 0 || now-k.marks[n-1].at >= markEvery {
		mark := usualMark{now, state.EMA, state.Variance}
		if k.clean != nil {
			mark = *k.clean
		}
		k.marks = append(k.marks, mark)
		k.marks = k.marks[max(0, len(k.marks)-marksKept):]
	}
}

// rollBack 留着的平时退回到坏起之前记下的最近一份；都比它晚（主控刚重启、坏了很久才看出来）时取最早的，一份都没有时就是现在学到的
func (k *keeper) rollBack(state *aiops.BaselineState, since int64) {
	at := usualMark{since, state.EMA, state.Variance}
	if k.clean != nil { // 好了又坏，中间没回到平时的范围：还是原来那一份
		at = *k.clean
	}
	for i := len(k.marks) - 1; i >= 0; i-- {
		at = k.marks[i]
		if at.at <= since {
			break
		}
	}
	k.clean, k.since, k.marks = &at, since, nil
}

// usual 给人看的平时；没在出事时就是学到的那一份
func (k *keeper) usual(state *aiops.BaselineState) *aiops.BaselineState {
	out := *state
	if k != nil && k.clean != nil {
		out.EMA, out.Variance = k.clean.ema, k.clean.variance
	}
	return &out
}

// describe 判定里写的平时与偏离换成留着的那一份；判成什么不改
func (k *keeper) describe(result *aiops.AnomalyResult) *aiops.AnomalyResult {
	if result == nil || k.clean == nil {
		return result
	}
	result.Baseline = k.clean.ema
	result.Deviation = deviationOf(result.MetricName, result.CurrentValue, k.clean.ema, k.clean.variance)
	return result
}

// SetTroubled 一个集群里现在有事件开着的实体，各从什么时候坏起。每轮 UpdateAt 之前给一次
func (m *StateManager) SetTroubled(clusterID string, since func(entityKey string) (time.Time, bool)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.troubled == nil {
		m.troubled = map[string]func(string) (time.Time, bool){}
	}
	m.troubled[clusterID] = since
}

// KeepLearned 人把现在的样子认作了新的平时：不等，马上按学到的算
func (m *StateManager) KeepLearned(clusterID, entityKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, k := range m.keepers {
		if key.entity == (aiops.EntityRef{ClusterID: clusterID, EntityKey: entityKey}) && k.clean != nil {
			delete(m.keepers, key)
			m.dirty[key] = true
		}
	}
}

// keep 学进一点之前先留好平时；调用方持锁
func (m *StateManager) keep(key baselineKey, state *aiops.BaselineState, value float64, now int64) *keeper {
	k := m.keepers[key]
	if k == nil {
		k = &keeper{}
		m.keepers[key] = k
	}
	var since time.Time
	var troubled bool
	if of := m.troubled[key.entity.ClusterID]; of != nil {
		since, troubled = of(key.entity.EntityKey)
	}
	k.before(state, value, troubled, since.Unix(), now)
	return k
}
