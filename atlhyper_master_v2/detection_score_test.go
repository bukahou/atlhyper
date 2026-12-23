package atlhyper_master_v2

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// 检测情形的三类
const (
	groupFault   = "故障"
	groupNormal  = "正常"
	groupDataGap = "断数据"
)

// detectionScenario 一个情形：集群里先有什么、怎么出事、有经验的值班的人期望平台怎么做
type detectionScenario struct {
	name, group string
	// usual 出事之前放多久的平时（0 = usualBefore）；startHour 平时从几点开始（0 = 上午九点）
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
	// notices 最多几条通知
	notices int
	// recovers 修好之后该自己恢复。没修好之前写成已恢复的，不管这一项都算错
	recovers bool
	// recordOnly 只记现状，不算分
	recordOnly bool
}

// 判定
const (
	verdictRight       = "对"
	verdictMissed      = "漏报"
	verdictFalse       = "误报"
	verdictLate        = "晚了"
	verdictWrongObject = "指错对象"
	verdictNoisy       = "通知太多"
	verdictSilent      = "没告诉人"
	verdictFalseClear  = "没好就写已恢复"
	verdictNoClear     = "好了没恢复"
	verdictRepeated    = "重复开"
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
	incidents string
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
	want := sc.want
	var right []*openedIncident
	collateral := 0
	var lines []string
	for _, inc := range out.early {
		lines = append(lines, "平时就开了 "+describeIncident(inc, out))
		s.falseOnes++
	}
	for _, inc := range out.incidents {
		lines = append(lines, describeIncident(inc, out))
		switch subject := plainSubject(inc.subject); {
		case inc.faultFrom().IsZero(): // 计划内的中断只记着，不通知、不催人
		case slices.Contains(want.on, subject):
			right = append(right, inc)
		case slices.Contains(want.also, subject):
			collateral++
		default:
			s.falseOnes++
		}
	}
	s.incidents = strings.Join(lines, "；")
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
		add(repeatedOn(right), verdictRepeated)
		add(clearedTooSoon(right, out), verdictFalseClear)
		add(want.recovers && len(right) > 0 && !cleared(right, out), verdictNoClear)
	}
	if len(want.on) == 0 { // 不该开事件、只该告诉人的
		add(want.tell && s.notices == 0, verdictSilent)
	}
	add(want.toldWithin > 0 && s.told > want.toldWithin, verdictLate)
	add(s.falseOnes > 0 && !s.has(verdictWrongObject), verdictFalse)
	add(s.notices > want.notices, verdictNoisy)
	if len(s.verdicts) == 0 {
		s.verdicts = []string{verdictRight}
	}
	return s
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
		return slices.ContainsFunc(inc.recovered, func(at time.Time) bool { return out.healed.IsZero() || at.Before(out.healed) })
	})
}

// cleared 修好之后，每一起都写成了已恢复（失联时关掉的不算在内）
func cleared(incidents []*openedIncident, out detectionOutcome) bool {
	return !slices.ContainsFunc(incidents, func(inc *openedIncident) bool {
		return inc.lost.IsZero() && !slices.ContainsFunc(inc.recovered, func(at time.Time) bool { return !at.Before(out.healed) })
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

// scoreBoard 分数表：合计在前，后面每个情形一行
func scoreBoard(scores []detectionScore) string {
	var b strings.Builder
	b.WriteString("检测情形的分数。答案按值班的人的期望写；改了检测之后分数变了，这份跟着变：对着看是变好还是变坏。\n重写：go test ./atlhyper_master_v2 -run TestDetectionScenarios -update-detection\n\n")
	writeTotals(&b, scores)
	span := func(d time.Duration) string {
		if d < 0 {
			return "—"
		}
		return spanText(d)
	}
	for _, group := range []string{groupFault, groupNormal, groupDataGap} {
		fmt.Fprintf(&b, "\n%s\n", group)
		rows := [][]string{{"情形", "判定", "多久开", "最晚", "多久告诉人", "通知/最多", "平台做了什么"}}
		for _, s := range scores {
			if s.sc.group != group {
				continue
			}
			latest := "—"
			if len(s.sc.want.on) > 0 {
				latest = spanText(s.sc.want.within)
			} else if s.sc.want.toldWithin > 0 {
				latest = spanText(s.sc.want.toldWithin) + "告诉"
			}
			rows = append(rows, []string{s.sc.name, strings.Join(s.verdicts, "、"), span(s.opened), latest, span(s.told), fmt.Sprintf("%d/%d", s.notices, s.sc.want.notices), cmp.Or(s.incidents, "没开事件")})
		}
		writeRows(&b, rows)
	}
	return b.String()
}

func writeTotals(b *strings.Builder, scores []detectionScore) {
	count := func(group string, when func(s detectionScore) bool) (n int) {
		for _, s := range scores {
			if (group == "" || s.sc.group == group) && !s.sc.want.recordOnly && when(s) {
				n++
			}
		}
		return n
	}
	all := func(detectionScore) bool { return true }
	should := func(s detectionScore) bool { return len(s.sc.want.on) > 0 }
	found := func(s detectionScore) bool { return should(s) && s.opened >= 0 }
	var took, told []time.Duration
	falseOnes := 0
	for _, s := range scores {
		falseOnes += s.falseOnes
		if s.sc.want.recordOnly || !should(s) {
			continue
		}
		if s.opened >= 0 {
			took = append(took, s.opened)
		}
		if s.told >= 0 {
			told = append(told, s.told)
		}
	}
	slices.Sort(took)
	slices.Sort(told)
	line := func(format string, args ...any) { fmt.Fprintf(b, format+"\n", args...) }
	line("全对 %d / %d", count("", func(s detectionScore) bool { return s.has(verdictRight) }), count("", all))
	line("该报的报出 %d / %d（其中没晚的 %d）", count("", found), count("", should), count("", func(s detectionScore) bool { return found(s) && !s.has(verdictLate) }))
	line("该告诉人的告诉了 %d / %d", count("", func(s detectionScore) bool { return s.sc.want.tell && s.notices > 0 }), count("", func(s detectionScore) bool { return s.sc.want.tell }))
	line("正常情形里没误报的 %d / %d；所有情形里不该开的一共开了 %d 起", count(groupNormal, func(s detectionScore) bool { return s.falseOnes == 0 }), count(groupNormal, all), falseOnes)
	line("没好就写已恢复 %d 个，好了没恢复 %d 个，通知太多 %d 个", count("", func(s detectionScore) bool { return s.has(verdictFalseClear) }),
		count("", func(s detectionScore) bool { return s.has(verdictNoClear) }), count("", func(s detectionScore) bool { return s.has(verdictNoisy) }))
	if len(took) > 0 && len(told) > 0 {
		line("报出来的，从出事到开事件的中位数 %s；告诉了人的，从出事到第一条通知的中位数 %s", spanText(took[len(took)/2]), spanText(told[len(told)/2]))
	}
}

// writeRows 按显示宽度对齐（汉字算两格）；最后一列不补空格
func writeRows(b *strings.Builder, rows [][]string) {
	width := func(s string) (n int) {
		for _, r := range s {
			if n++; r >= 0x2e80 {
				n++
			}
		}
		return n
	}
	widest := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widest[i] = max(widest[i], width(cell))
		}
	}
	for _, row := range rows {
		for i, cell := range row {
			b.WriteString(cell)
			if i < len(row)-1 {
				b.WriteString(strings.Repeat(" ", widest[i]-width(cell)) + " | ")
			}
		}
		b.WriteString("\n")
	}
}
