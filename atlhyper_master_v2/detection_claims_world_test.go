package atlhyper_master_v2

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 小集群里另外几样：链路晚到、写不进库之后补写、一台节点的 Agent 没了、一台节点的时钟不对、
// 新版本只换了一部分、各段时间的请求都留着（发布前后的对比要查）

// claimWorld 20001 号起与 detection_claims_* 的例子才用的
type claimWorld struct {
	// lateBy 链路晚这么久才查得到（不到半分钟）；backlog 库写不进去的这一段，先攒着的
	lateBy   time.Duration
	backlog  *sceneBacklog
	lateRest map[*sceneApp]trafficSlot
	lateRng  *rand.Rand
	// archive 各服务每一格的请求；nil = 不留。ships 另外照 NewMaster 看每次发布之后有没有变差
	archive map[string][]archivedSlot
	ships   bool
	// certs 各域名的证书什么时候到期
	certs map[string]time.Time
}

type archivedSlot struct {
	at time.Time // 这一格的末尾
	s  trafficSlot
}

type sceneBacklog struct{ slots []backlogSlot }

type backlogSlot struct {
	a        *sceneApp
	at       time.Time
	s, entry trafficSlot
}

func (s trafficSlot) plus(o trafficSlot) trafficSlot {
	s.calls, s.errors, s.sumMs, s.logErrors = s.calls+o.calls, s.errors+o.errors, s.sumMs+o.sumMs, s.logErrors+o.logErrors
	s.last, s.slow = max(s.last, o.last), max(s.slow, o.slow)
	latency := make([]float32, latencyBins)
	copy(latency, s.latency)
	for i, n := range o.latency {
		latency[i] += n
	}
	s.latency = latency
	return s
}

// split 分成两份：头一份大约占 share，两份加起来还是原来的
func (s trafficSlot) split(rng *rand.Rand, share float64) (part, rest trafficSlot) {
	part = s.sampled(rng, share)
	part.logErrors, part.errors = 0, min(part.errors, s.errors)
	rest = s
	rest.calls, rest.errors, rest.sumMs = s.calls-part.calls, s.errors-part.errors, s.sumMs-part.sumMs
	rest.latency = slices.Clone(s.latency)
	for i, n := range part.latency {
		rest.latency[i] -= n
	}
	if rest.calls == 0 {
		rest = trafficSlot{logErrors: s.logErrors}
	}
	return part, rest
}

// amend 以前的一格里补进后来才到的；back 0 = 最后放进来的那一格
func (w *trafficWindow) amend(back int, s trafficSlot) {
	if back < 0 || back >= serviceSlots || s.calls+s.logErrors == 0 {
		return
	}
	slot := &w.slots[(w.next-1-back+2*serviceSlots)%serviceSlots]
	*slot = slot.plus(s)
	w.calls, w.errors, w.sumMs = w.calls+s.calls, w.errors+s.errors, w.sumMs+s.sumMs
	for i, n := range s.latency {
		w.latency[i] += n
	}
}

// at 倒数第几格；负数 = 时刻在将来的（那台节点的钟快了）
func (w *trafficWindow) at(back int) *trafficSlot {
	if back < 0 {
		return &w.future[-back-1]
	}
	return &w.slots[(w.next-1-back+2*serviceSlots)%serviceSlots]
}

// withFuture 查的时候只有下限，时刻在将来的也算在这十五分钟里
func (w *trafficWindow) withFuture() *trafficWindow {
	if len(w.future) == 0 {
		return w
	}
	all := *w
	for _, s := range w.future {
		all.calls, all.errors, all.sumMs = all.calls+s.calls, all.errors+s.errors, all.sumMs+s.sumMs
		for i, n := range s.latency {
			all.latency[i] += n
		}
	}
	return &all
}

// arrives 这一格里此刻查得到的；还没到的留着，以后补进去
func (w *sceneWorld) arrives(a *sceneApp, at time.Time, s, entry trafficSlot) (trafficSlot, trafficSlot) {
	if w.backlog != nil {
		w.backlog.slots = append(w.backlog.slots, backlogSlot{a, at, s, entry})
		return s, entry // 采集器停着的那一处会清空它
	}
	full := s
	if frac, skew := w.offClock(a, at); frac > 0 && s.calls > 0 {
		var part trafficSlot
		part, s = s.split(w.lateRng, frac)
		if slots := int(skew.Abs() / sceneSlot); skew < 0 {
			a.window.amend(slots-1, part)
			w.hours.add(a.name, at.Add(skew), part)
		} else {
			for len(a.window.future) <= slots {
				a.window.future = append(a.window.future, trafficSlot{})
			}
			part.last += int64(skew)
			a.window.future[slots] = part // 下面往前挪一格
		}
	}
	if len(a.window.future) > 0 {
		s = s.plus(a.window.future[0])
		a.window.future = append(a.window.future[1:], trafficSlot{})
	}
	if w.lateBy > 0 {
		if w.lateRest == nil {
			w.lateRest = map[*sceneApp]trafficSlot{}
		}
		a.window.amend(0, w.lateRest[a])
		w.hours.add(a.name, at.Add(-sceneSlot), w.lateRest[a])
		var rest trafficSlot
		s, rest = s.split(w.lateRng, 1-w.lateBy.Seconds()/sceneSlot.Seconds())
		s.logErrors, rest.logErrors = rest.logErrors, 0
		s.last -= int64(w.lateBy)
		w.lateRest[a] = rest
	}
	w.file(a, at, full)
	return s, entry
}

func (w *sceneWorld) file(a *sceneApp, at time.Time, s trafficSlot) {
	if w.archive != nil {
		w.archive[a.name] = append(w.archive[a.name], archivedSlot{at, s})
	}
}

// writeStops 库写不进去：采集器攒着，什么都没丢，只是查不到；writeResumes 写得进去了，攒着的一下子补齐
func (w *sceneWorld) writeStops() {
	w.setGap(false, true)
	w.backlog = &sceneBacklog{}
}

func (w *sceneWorld) writeResumes() {
	held := w.backlog.slots
	w.backlog = nil
	w.setGap(false, false)
	for _, one := range held {
		back := int(w.filled.Sub(one.at) / sceneSlot)
		one.a.window.amend(back, one.s)
		one.a.entered.amend(back, one.entry)
		w.hours.add(one.a.name, one.at, one.s)
		w.file(one.a, one.at, one.s)
		if one.a.host != "" {
			alive, _ := w.capacity(one.a, one.at)
			w.probeOnce(one.a, one.at, alive > 0 && w.failure(one.a, one.at) < 0.5)
		}
	}
}

// heartbeat 节点就绪条件里的心跳时刻：kubelet 五分钟写一次，按这台自己的钟；连不上之后不再写
func (n *sceneNode) heartbeat(now time.Time) time.Time {
	if n.lostAt.IsZero() && now.Sub(n.beatAt) >= 5*time.Minute {
		n.beat, n.beatAt = now.Add(n.skew), now
	}
	return n.beat
}

// offClock 这个服务有几成请求落在时钟不对的那台节点上，差多少
func (w *sceneWorld) offClock(a *sceneApp, at time.Time) (frac float64, skew time.Duration) {
	return w.shareOn(a, at, func(n *sceneNode) bool {
		if n.skew != 0 {
			skew = n.skew
		}
		return n.skew != 0
	}), skew
}

// shareOn 接得了请求的副本里几成在这样的节点上
func (w *sceneWorld) shareOn(a *sceneApp, at time.Time, is func(n *sceneNode) bool) float64 {
	on, all := 0.0, 0.0
	for _, p := range a.pods {
		if n := w.node(p.node); w.serving(p, at) {
			if all++; is(n) {
				on++
			}
		}
	}
	return on / math.Max(all, 1)
}

// seenLogs Agent 没了的那台节点上，容器写的日志没人收
func (w *sceneWorld) seenLogs(a *sceneApp, at time.Time, n int64) int64 {
	if !slices.ContainsFunc(w.nodes, func(n *sceneNode) bool { return n.blind }) {
		return n
	}
	return int64(math.Round(float64(n) * (1 - w.shareOn(a, at, func(n *sceneNode) bool { return n.blind }))))
}

// newerWorse 某个版本比原来差：慢几倍、多失败几成、接不接得到请求
type newerWorse struct {
	slower, fails float64
	silent        bool
}

// newerAt 此刻接请求的副本里几成是差的那个版本，差成什么样
func (w *sceneWorld) newerAt(a *sceneApp, at time.Time) (share float64, bad newerWorse) {
	alive := 0.0
	for _, p := range a.pods {
		if !w.serving(p, at) {
			continue
		}
		alive++
		if b, ok := a.worseRevs[p.rev]; ok {
			share, bad = share+1, b
		}
	}
	return share / math.Max(alive, 1), bad
}

// holding 换到一部分就停着（kubectl rollout pause，或分批）
func (a *sceneApp) holding(now time.Time) bool { return now.Before(a.holdUntil) }

// RunInto 主控经 Agent 查一段时间里各服务的统计（apmwindow.Querier）
func (w *sceneWorld) RunInto(_ context.Context, _, _ string, q command.QueryParams, _ time.Duration, out any) error {
	p, ok := q.(command.QueryTracesParams)
	from, err1 := time.Parse(time.RFC3339, p.StartTime)
	to, err2 := time.Parse(time.RFC3339, p.EndTime)
	if err := errors.Join(err1, err2); !ok || err != nil {
		return errors.Join(errors.New("没想到会这样查"), err)
	}
	if w.offline || w.queriesFail || w.backlog != nil {
		return errors.New("查不了")
	}
	if p.SubAction == command.TraceServicesSeries {
		return w.series(from, to, out)
	}
	rows := []apm.APMService{}
	for _, a := range w.apps {
		sum := trafficWindow{}
		for _, one := range slices.Backward(w.archive[a.name]) {
			if one.at.Add(-sceneSlot).Before(from) {
				break
			}
			if one.at.After(to) {
				continue
			}
			sum.calls, sum.errors, sum.sumMs = sum.calls+one.s.calls, sum.errors+one.s.errors, sum.sumMs+one.s.sumMs
			for i, n := range one.s.latency {
				sum.latency[i] += n
			}
		}
		if row, ok := sum.row(a); ok {
			row.RPS = float64(sum.calls) / to.Sub(from).Seconds()
			rows = append(rows, row)
		}
	}
	raw, err := json.Marshal(rows)
	*(out.(*json.RawMessage)) = raw
	return err
}
