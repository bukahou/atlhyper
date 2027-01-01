package atlhyper_master_v2

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 从真的坏到开事件、到告诉人，从真的好到写成已恢复，各要多久；说的起止与真的差多少。
// 放检测情形或一批随机种子时加 -timing 文件名，写出逐处与中位数

var writeTiming = flag.String("timing", "", "从坏到开、到告诉人，从好到写成已恢复各要多久，写到这个文件（情形与随机种子都能用）")

// saidSpan 平台说的一段：从什么时候坏到什么时候；to 零 = 还没好
type saidSpan struct{ from, to time.Time }

// noteSaid 一次变化里说的起止
func noteSaid(said []saidSpan, t aiops.IncidentTransition) []saidSpan {
	switch t.Kind {
	case aiops.TransitionCreated, aiops.TransitionRecurred:
		return append(said, saidSpan{from: t.EpisodeStartedAt})
	case aiops.TransitionRecoveryStarted:
		if len(said) > 0 {
			said[len(said)-1].to = t.AnomalyEndedAt()
		}
	}
	return said
}

// timed 一处故障：从真的坏、真的好算起的几个时长；-1 = 没有
type timed struct {
	name, subject          string
	lasted                 time.Duration // 真的坏了多久；0 = 一直没好
	opened, told, cleared  time.Duration
	startOff, endOff       time.Duration // 说的开始、结束比真的晚多少
	hasStart, hasEnd, slow bool          // slow 慢慢变坏的：没有哪一刻是「开始坏」，只算好了之后的
}

func (t timed) service() bool { return aiops.ExtractEntityType(plainSubject(t.subject)) == "service" }

const noTime = time.Duration(-1)

// timedOf 一个检测情形里开在对的对象上的第一起
func timedOf(sc detectionScenario, out detectionOutcome) (timed, bool) {
	i := slices.IndexFunc(out.incidents, func(inc *openedIncident) bool {
		return !inc.faultFrom().IsZero() && slices.Contains(sc.want.on, plainSubject(inc.subject))
	})
	if i < 0 || sc.want.recordOnly {
		return timed{}, false
	}
	inc := out.incidents[i]
	one := timed{name: sc.name, subject: inc.subject, opened: inc.at.Sub(out.broke), told: noTime, cleared: noTime, slow: strings.Contains(sc.name, "慢慢") || strings.Contains(sc.name, "漏")}
	if len(out.told) > 0 {
		one.told = out.told[0].at.Sub(out.broke)
	}
	if !out.healed.IsZero() {
		one.lasted = out.healed.Sub(out.broke)
	}
	one.compare(inc.said, inc.recovered, out.broke, out.healed)
	return one, true
}

func (t *timed) compare(said []saidSpan, recovered []time.Time, broke, healed time.Time) {
	if len(said) == 0 {
		return
	}
	t.hasStart, t.startOff = true, said[0].from.Sub(broke)
	if healed.IsZero() {
		return
	}
	for _, at := range recovered {
		if !at.Before(healed) {
			t.cleared = at.Sub(healed)
			break
		}
	}
	if last := said[len(said)-1]; !last.to.IsZero() && t.cleared >= 0 {
		t.hasEnd, t.endOff = true, last.to.Sub(healed)
	}
}

// timedRandom 一个随机种子里各件故障：开在它自己身上的第一起。前后还有别的故障的说不清是谁的，不算
func timedRandom(r *randomResult) (all []timed) {
	j := &randomJudge{r.truth, r.history, r.verdict}
	for _, e := range r.truth.events {
		if !e.fault() || slices.ContainsFunc(r.truth.events, func(o *liveEvent) bool {
			return o != e && (o.fault() || o.gap()) && o.from.Before(e.until(r.truth).Add(time.Hour)) && o.until(r.truth).After(e.from.Add(-time.Hour)) && (o.gap() || overlap(o.reach(r.truth), e.own(r.truth)))
		}) {
			continue
		}
		i := slices.IndexFunc(j.h.incidents, func(inc *pastIncident) bool {
			at := inc.faultAt()
			return !at.IsZero() && slices.Contains(e.own(r.truth), inc.name) && !at.Before(e.from) && at.Before(e.until(r.truth).Add(calmAfter))
		})
		if i < 0 {
			continue
		}
		inc := j.h.incidents[i]
		one := timed{name: fmt.Sprintf("%d %s", r.plan.seed, e), subject: inc.subject, opened: inc.faultAt().Sub(e.from), told: noTime, cleared: noTime, slow: e.ramp > 5*time.Minute || e.is(faultLeak)}
		for _, item := range j.h.told {
			if item.incident == inc.id && !item.recovered {
				one.told = item.at.Sub(e.from)
				break
			}
		}
		var said []saidSpan
		var recovered []time.Time
		for n, step := range inc.steps {
			said = noteSaid(said, step)
			if step.Kind == aiops.TransitionRecoveryStarted {
				recovered = append(recovered, inc.when[n])
			}
		}
		if !e.to.IsZero() {
			one.lasted = e.to.Sub(e.from)
		}
		one.compare(said, recovered, e.from, e.to)
		all = append(all, one)
	}
	return all
}

func medianOf(list []time.Duration) string {
	if len(list) == 0 {
		return "—"
	}
	slices.Sort(list)
	return fmt.Sprintf("%s（最慢 %s，%d 处）", spanText(list[len(list)/2]), spanText(list[len(list)-1]), len(list))
}

// timingTotals 各类的中位数与最慢
func timingTotals(all []timed) string {
	var b strings.Builder
	for _, group := range []struct {
		name string
		in   func(t timed) bool
	}{
		{"服务类，坏了五分钟以上", func(t timed) bool { return t.service() && (t.lasted == 0 || t.lasted >= 5*time.Minute) }},
		{"服务类，不到五分钟就好了", func(t timed) bool { return t.service() && t.lasted > 0 && t.lasted < 5*time.Minute }},
		{"别的（工作负载、节点、入口、定时任务）", func(t timed) bool { return !t.service() }},
	} {
		var opened, told, cleared, startOff, endOff []time.Duration
		some := false
		for _, t := range all {
			if !group.in(t) {
				continue
			}
			if some = true; !t.slow {
				opened = append(opened, t.opened)
			}
			if t.told >= 0 && !t.slow {
				told = append(told, t.told)
			}
			if t.cleared >= 0 {
				cleared = append(cleared, t.cleared)
			}
			if t.hasStart && !t.slow {
				startOff = append(startOff, t.startOff.Abs())
			}
			if t.hasEnd {
				endOff = append(endOff, t.endOff.Abs())
			}
		}
		if some {
			fmt.Fprintf(&b, "%s：坏到开事件 %s；坏到告诉人 %s；好到写成已恢复 %s；说的开始差 %s；说的结束差 %s\n", group.name, medianOf(opened), medianOf(told), medianOf(cleared), medianOf(startOff), medianOf(endOff))
		}
	}
	return b.String()
}

func timingsOf(scores []detectionScore) (all []timed) {
	for _, s := range scores {
		all = append(all, s.timing...)
	}
	return all
}

// timingBoard 各类的中位数，后面逐处
func timingBoard(all []timed) string {
	var b strings.Builder
	b.WriteString(timingTotals(all))
	text := func(d time.Duration, ok bool) string {
		if !ok {
			return "—"
		}
		return spanText(d)
	}
	b.WriteString("\n情形\t对象\t真的坏了多久\t坏到开\t坏到告诉人\t好到写成已恢复\t说的开始晚多少\t说的结束晚多少\n")
	for _, t := range all {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.name, t.subject, text(t.lasted, t.lasted > 0), spanText(t.opened), text(t.told, t.told >= 0), text(t.cleared, t.cleared >= 0), text(t.startOff, t.hasStart), text(t.endOff, t.hasEnd))
	}
	return b.String()
}

func saveTiming(t *testing.T, all []timed) {
	t.Helper()
	if *writeTiming == "" {
		return
	}
	slices.SortStableFunc(all, func(a, b timed) int { return cmp.Compare(a.subject, b.subject) })
	if err := os.WriteFile(*writeTiming, []byte(timingBoard(all)), 0o644); err != nil {
		t.Fatal(err)
	}
}
