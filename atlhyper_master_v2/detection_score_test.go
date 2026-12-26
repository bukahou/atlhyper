package atlhyper_master_v2

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// 检测情形的四类
const (
	groupFault    = "故障"
	groupNormal   = "正常"
	groupDataGap  = "断数据"
	groupTogether = "归组"
)

// detectionScenario 一个情形：集群里先有什么、怎么出事、有经验的值班的人期望平台怎么做
type detectionScenario struct {
	name, group string
	// usual 出事之前放多久的平时（0 = usualBefore；短的用 shortUsual）；startHour 平时从几点开始（0 = 上午九点）
	usual     time.Duration
	startHour float64
	world     func(w *sceneWorld) // 在默认的小集群上改；nil = 不改
	want      detectionAnswer
	play      func(p *detectionPlay)
}

// detectionAnswer 答案。⛔ 按值班的人的期望写，不照现在的结果改；要改时在提交信息里写明为什么原来的期望不对
type detectionAnswer struct {
	// on 开在其中任一个身上都算对；空 = 不该开
	on []string
	// also 跟着一起坏的：开了不算误报，但只开在它们身上算指错对象
	also []string
	// within 从出事起最晚多久该开
	within time.Duration
	// tell 该告诉人（一直不好、要人去处理的）；自己就好了的不要求
	tell bool
	// toldWithin 从出事起最晚多久该告诉人（0 = 不限）
	toldWithin time.Duration
	// firstSays 第一条通知里该写到谁（好几样一起坏时，先告诉人的该是源头）；空 = 不限
	firstSays string
	// whole 都是一件事：到修好的时候（没修好就到最后），开了的几起该归成一组，源头是 on 里的
	whole bool
	// second 同时（或稍后）出的另一件不相干的事：也该开、该告诉人，⛔ 不与第一件归在一起；nil = 没有
	second *secondFault
	// mayRepeat 隔了几个小时又坏的：同一个对象开几起都行
	mayRepeat bool
	// notices 最多几条通知
	notices int
	// recovers 修好之后该自己恢复。没修好之前写成已恢复的，不管这一项都算错
	recovers bool
	// recordOnly 只记现状，不算分
	recordOnly bool
}

// secondFault 另一件不相干的事；时刻从它自己出事算起（detectionPlay.second，没设就与第一件同时）
type secondFault struct {
	on                 []string
	says               string // 告诉它的那条通知里该写到谁
	within, toldWithin time.Duration
}

// 判定
const (
	verdictRight       = "对"
	verdictMissed      = "漏报"
	verdictFalse       = "误报"
	verdictLate        = "晚了"
	verdictToldLate    = "告诉得晚"
	verdictWrongObject = "指错对象"
	verdictNoisy       = "通知太多"
	verdictSilent      = "没告诉人"
	verdictFalseClear  = "没好就写已恢复"
	verdictNoClear     = "好了没恢复"
	verdictRepeated    = "重复开"
	verdictSplit       = "没归到一起"
	verdictMerged      = "混成一起"
	verdictWrongRoot   = "源头不对"
	verdictWrongFirst  = "先说的不是源头"
	verdictSecond      = "另一件"
	verdictRecorded    = "只记现状"
)

// detectionScore 一个情形的得分
type detectionScore struct {
	sc        detectionScenario
	verdicts  []string
	opened    time.Duration // 从出事到开在对的对象上；-1 = 没开
	told      time.Duration // 从出事到第一条通知；-1 = 没有
	notices   int
	falseOnes int // 不该开的几起
	// things 到修好的时候，开了的几起归成了几组（计划内的不算）
	things    int
	incidents string
	timing    []timed // 开在对的对象上的第一起，从真的坏、真的好算起各要多久；没有为空
}

func (s detectionScore) has(verdict string) bool { return slices.Contains(s.verdicts, verdict) }

// plainSubject 主体键去掉服务的环境（shop/service/checkout@prod → shop/service/checkout）
func plainSubject(key string) string {
	name, _, _ := strings.Cut(key, "@")
	return name
}

func scoreDetection(sc detectionScenario, out detectionOutcome) detectionScore {
	s := detectionScore{sc: sc, opened: -1, told: -1, notices: len(out.told)}
	if len(out.told) > 0 {
		s.told = out.told[0].at.Sub(out.broke)
	}
	if one, ok := timedOf(sc, out); ok {
		s.timing = []timed{one}
	}
	want := sc.want
	var right []*openedIncident
	collateral := 0
	var second, faults []*openedIncident
	var lines []string
	for _, inc := range out.early {
		lines = append(lines, "平时就开了 "+describeIncident(inc, out))
		s.falseOnes++
	}
	for _, inc := range out.incidents {
		lines = append(lines, describeIncident(inc, out))
		if !inc.faultFrom().IsZero() {
			faults = append(faults, inc)
		}
		switch subject := plainSubject(inc.subject); {
		case inc.faultFrom().IsZero(): // 计划内的中断只记着，不通知、不催人
		case want.second != nil && slices.Contains(want.second.on, subject):
			second = append(second, inc)
		case slices.Contains(want.on, subject):
			right = append(right, inc)
		case slices.Contains(want.also, subject):
			collateral++
		default:
			s.falseOnes++
		}
	}
	s.incidents = strings.Join(lines, "；")
	s.things = countThings(faults, out)
	for _, inc := range right {
		if took := inc.faultFrom().Sub(out.broke); s.opened < 0 || took < s.opened {
			s.opened = took
		}
	}
	if want.recordOnly {
		s.verdicts, s.falseOnes = []string{verdictRecorded}, 0
		return s
	}
	add := func(when bool, verdict string) {
		if when {
			s.verdicts = append(s.verdicts, verdict)
		}
	}
	if len(want.on) > 0 {
		add(len(right) == 0 && collateral+s.falseOnes == 0, verdictMissed)
		add(len(right) == 0 && collateral+s.falseOnes > 0, verdictWrongObject)
		add(s.opened > want.within, verdictLate)
		add(want.tell && s.notices == 0, verdictSilent)
		add(!want.mayRepeat && repeatedOn(right), verdictRepeated)
		add(clearedTooSoon(right, out), verdictFalseClear)
		add(want.recovers && len(right) > 0 && !cleared(right, out), verdictNoClear)
	}
	if len(want.on) == 0 { // 不该开事件、只该告诉人的
		add(want.tell && s.notices == 0, verdictSilent)
	}
	add(want.toldWithin > 0 && s.told > want.toldWithin, verdictToldLate)
	add(want.firstSays != "" && s.notices > 0 && !strings.Contains(fmt.Sprint(out.told[0].detail), want.firstSays), verdictWrongFirst)
	if want.whole && len(right) > 0 {
		add(s.things > 1, verdictSplit)
		add(!slices.Contains(want.on, plainSubject(rootOf(right[0], out).subject)), verdictWrongRoot)
	}
	if want.second != nil {
		s.verdicts = append(s.verdicts, scoreSecond(want.second, right, second, out)...)
	}
	add(s.falseOnes > 0 && !s.has(verdictWrongObject), verdictFalse)
	add(s.notices > want.notices, verdictNoisy)
	if len(s.verdicts) == 0 {
		s.verdicts = []string{verdictRight}
	}
	return s
}

// scoreSecond 另一件不相干的事：开没开、晚不晚、告诉没告诉人、有没有与第一件混在一起
func scoreSecond(want *secondFault, first, second []*openedIncident, out detectionOutcome) (verdicts []string) {
	since := out.second
	if since.IsZero() {
		since = out.broke
	}
	if len(second) == 0 {
		verdicts = append(verdicts, verdictSecond+verdictMissed)
	} else if second[0].faultFrom().Sub(since) > want.within {
		verdicts = append(verdicts, verdictSecond+verdictLate)
	}
	told := slices.IndexFunc(out.told, func(l flowLine) bool { return !l.at.Before(since) && strings.Contains(fmt.Sprint(l.detail), want.says) })
	if told < 0 {
		verdicts = append(verdicts, verdictSecond+verdictSilent)
	} else if out.told[told].at.Sub(since) > want.toldWithin {
		verdicts = append(verdicts, verdictSecond+verdictToldLate)
	}
	for _, a := range first {
		if slices.ContainsFunc(second, func(b *openedIncident) bool {
			return rootOf(a, out) == rootOf(b, out) || (a.group != "" && a.group == b.group)
		}) {
			return append(verdicts, verdictMerged)
		}
	}
	return verdicts
}

// countThings 这几起归成了几组：连在一起的（归到同一个源头、或同一组）算一组
func countThings(incidents []*openedIncident, out detectionOutcome) int {
	seen := map[string]bool{}
	for _, inc := range incidents {
		seen[out.parties[inc.id]] = true
	}
	return len(seen)
}

// rootOf 顺着「归到谁下面」走到的最上面那一起
func rootOf(inc *openedIncident, out detectionOutcome) *openedIncident {
	for range len(out.incidents) {
		i := slices.IndexFunc(out.incidents, func(o *openedIncident) bool { return o.id == inc.under })
		if i < 0 {
			break
		}
		inc = out.incidents[i]
	}
	return inc
}

// repeatedOn 同一个对象、同一件事开了不止一起
func repeatedOn(incidents []*openedIncident) bool {
	seen := map[string]bool{}
	for _, inc := range incidents {
		if seen[inc.subject] {
			return true
		}
		seen[inc.subject] = true
	}
	return false
}

// clearedTooSoon 还没修好就写成了已恢复
func clearedTooSoon(incidents []*openedIncident, out detectionOutcome) bool {
	return slices.ContainsFunc(incidents, func(inc *openedIncident) bool {
		return slices.ContainsFunc(inc.recovered, func(at time.Time) bool { return (out.healed.IsZero() || at.Before(out.healed)) && !out.fine(at) })
	})
}

// cleared 修好之后，每一起都写成了已恢复（失联时关掉的不算在内）；坏了几次的，写在中间好着的那几段里也算
func cleared(incidents []*openedIncident, out detectionOutcome) bool {
	return !slices.ContainsFunc(incidents, func(inc *openedIncident) bool {
		return inc.lost.IsZero() && !slices.ContainsFunc(inc.recovered, func(at time.Time) bool { return !at.Before(out.healed) || out.fine(at) })
	})
}

var severityWords = map[string]string{"critical": "严重", "high": "高", "medium": "中", "low": "低"}

// describeIncident 「shop/deployment/checkout 高 3分10秒开、升级、30分写成已恢复」（时间都从出事算起）
func describeIncident(inc *openedIncident, out detectionOutcome) string {
	text := fmt.Sprintf("%s %s %s开", inc.subject, cmp.Or(severityWords[inc.severity], inc.severity), spanText(inc.at.Sub(out.broke)))
	switch {
	case inc.expected && inc.overdue.IsZero():
		text += "（计划内）"
	case inc.expected:
		text += "（计划内，" + spanText(inc.overdue.Sub(out.broke)) + "转成故障）"
	}
	if inc.escalated {
		text += "、升级"
	}
	for _, at := range inc.recovered {
		text += "、" + spanText(at.Sub(out.broke)) + "写成已恢复"
	}
	if inc.recurred > 0 {
		text += fmt.Sprintf("、又出 %d 次", inc.recurred)
	}
	if !inc.lost.IsZero() {
		text += "、" + spanText(inc.lost.Sub(out.broke)) + "按失联关掉"
	}
	return text
}

func spanText(d time.Duration) string {
	sign := ""
	if d < 0 {
		sign, d = "-", -d
	}
	d = d.Round(time.Second)
	switch h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60; {
	case h > 0:
		return fmt.Sprintf("%s%d时%02d分", sign, h, m)
	case m > 0 && s > 0:
		return fmt.Sprintf("%s%d分%02d秒", sign, m, s)
	case m > 0:
		return fmt.Sprintf("%s%d分", sign, m)
	default:
		return fmt.Sprintf("%s%d秒", sign, s)
	}
}
