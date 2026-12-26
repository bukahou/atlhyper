package atlhyper_master_v2

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// detectionGroups 分数表里各类的先后
var detectionGroups = []string{groupFault, groupNormal, groupDataGap, groupTogether}

// scoreBoard 分数表：合计在前，后面每个情形一行
func scoreBoard(test string, scores []detectionScore) string {
	var b strings.Builder
	b.WriteString("检测情形的分数。答案按值班的人的期望写；改了检测之后分数变了，这份跟着变：对着看是变好还是变坏。\n重写：go test ./atlhyper_master_v2 -run " + test + " -update-detection\n\n")
	writeTotals(&b, scores)
	span := func(d time.Duration) string {
		if d < 0 {
			return "—"
		}
		return spanText(d)
	}
	for _, group := range detectionGroups {
		if !slices.ContainsFunc(scores, func(s detectionScore) bool { return s.sc.group == group }) {
			continue
		}
		fmt.Fprintf(&b, "\n%s\n", group)
		rows := [][]string{{"情形", "判定", "多久开", "最晚", "多久告诉人", "最晚", "通知/最多", "平台做了什么"}}
		for _, s := range scores {
			if s.sc.group != group {
				continue
			}
			latest, toldLatest := "—", "—"
			if len(s.sc.want.on) > 0 {
				latest = spanText(s.sc.want.within)
			}
			if s.sc.want.toldWithin > 0 {
				toldLatest = spanText(s.sc.want.toldWithin)
			}
			did := cmp.Or(s.incidents, "没开事件")
			if group == groupTogether {
				did = fmt.Sprintf("归成 %d 组：%s", s.things, did)
			}
			rows = append(rows, []string{s.sc.name, strings.Join(s.verdicts, "、"), span(s.opened), latest, span(s.told), toldLatest, fmt.Sprintf("%d/%d", s.notices, s.sc.want.notices), did})
		}
		writeRows(&b, rows)
	}
	return b.String()
}

// writeTotals 合计与各类的小计，再加各要多久的中位数
func writeTotals(b *strings.Builder, scores []detectionScore) {
	rows := [][]string{{"", "全对", "该报的报出", "其中没晚", "该告诉人的告诉了", "其中没晚", "不该开的", "没好就写已恢复", "好了没恢复", "通知太多"}}
	for _, group := range append(slices.Clone(detectionGroups), "合计") {
		rows = append(rows, totalsOf(group, scores))
	}
	writeRows(b, rows)
	var took, told []time.Duration
	for _, s := range scores {
		if len(s.sc.want.on) == 0 || s.sc.want.recordOnly {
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
	if len(took) > 0 && len(told) > 0 {
		fmt.Fprintf(b, "报出来的，从出事到开事件的中位数 %s；告诉了人的，从出事到第一条通知的中位数 %s\n", spanText(took[len(took)/2]), spanText(told[len(told)/2]))
	}
	b.WriteString(timingTotals(timingsOf(scores)))
}

// totalsOf 一类（或合计）的一行
func totalsOf(group string, scores []detectionScore) []string {
	var all, right, should, found, inTime, tell, told, toldInTime, falseOnes, falseClear, noClear, noisy int
	count := func(when bool, n *int) {
		if when {
			*n++
		}
	}
	for _, s := range scores {
		if s.sc.want.recordOnly || (group != "合计" && s.sc.group != group) {
			continue
		}
		reported := len(s.sc.want.on) > 0 && s.opened >= 0
		notified := s.sc.want.tell && s.notices > 0
		all++
		falseOnes += s.falseOnes
		count(s.has(verdictRight), &right)
		count(len(s.sc.want.on) > 0, &should)
		count(reported, &found)
		count(reported && !s.has(verdictLate), &inTime)
		count(s.sc.want.tell, &tell)
		count(notified, &told)
		count(notified && !s.has(verdictToldLate), &toldInTime)
		count(s.has(verdictFalseClear), &falseClear)
		count(s.has(verdictNoClear), &noClear)
		count(s.has(verdictNoisy), &noisy)
	}
	of := func(n, all int) string { return fmt.Sprintf("%d / %d", n, all) }
	return []string{group, of(right, all), of(found, should), strconv.Itoa(inTime), of(told, tell), strconv.Itoa(toldInTime),
		fmt.Sprintf("%d 起", falseOnes), strconv.Itoa(falseClear), strconv.Itoa(noClear), strconv.Itoa(noisy)}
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
