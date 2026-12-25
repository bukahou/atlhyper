package atlhyper_master_v2

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// 半夜被吵醒的人只看手机上那一条：哪个服务、出了什么事、多严重、谁引起的、好了没有，说得清吗

var (
	// emptyWords 摘要里只说「平台觉得严重」、没说出了什么事的话
	emptyWords = regexp.MustCompile(`严重度升高为\S+?（峰值风险 \d+）|风险持续偏高|已升级为事件|（峰值风险 \d+）|恢复后再次出现，第 \d+ 次复发|近 \d+ 小时内反复 \d+ 次|未达事件级别|其他指标异常|变重了：\S+ → \S+|变重了，现在是\S+|又出现了：?|近 \d+ 小时第 \d+ 次了|[，；：·（）\s]`)
	riskNumber = regexp.MustCompile(`峰值风险 \d+|第 \d+ 次`)
	callsText  = regexp.MustCompile(`每分钟请求数 (\d+(?:\.\d+)?) 个`)
	againWords = regexp.MustCompile(`再次出现|反复|又`)
	// simplified 日文里不写的简体字
	simplified = regexp.MustCompile(`[务错级请这严发达压钟预应们还么终单续缓启态连败资节间题开关]`)
)

// onlyRaised 只说变重了，没说出了什么事
func onlyRaised(title string) bool {
	_, summary := summaryOf(title)
	return strings.Contains(summary, "变重了") && emptyWords.ReplaceAllString(summary, "") == ""
}

// summaryOf 标题里主体后面的那几段（严重度 · 主体 · 摘要 · 源头）
func summaryOf(title string) (severity, summary string) {
	if strings.HasPrefix(title, "[") {
		_, title, _ = strings.Cut(title, "] ")
	}
	parts := strings.Split(title, " · ")
	if len(parts) < 3 {
		return parts[0], strings.Join(parts[1:], " · ")
	}
	rest := slices.DeleteFunc(parts[2:], func(part string) bool { return strings.HasPrefix(part, "源头：") })
	return parts[0], strings.Join(rest, " · ")
}

// judgeTold 通知的字
func (j *randomJudge) judgeTold() {
	if lang := sceneLanguage(); lang != "zh" {
		j.judgeLanguage(string(lang))
		return
	}
	first := map[string]bool{}
	for _, item := range j.h.told {
		if utf8.RuneCountInString(item.title) > longTitle {
			j.v.unclear[asideLong]++
		}
		if item.recovered || item.incident == "" || first[item.incident] {
			continue
		}
		first[item.incident] = true
		_, summary := summaryOf(item.title)
		if emptyWords.ReplaceAllString(summary, "") == "" {
			j.wrong(textNothing, strings.Join(item.names, "、"), item.at, "%s", item.title)
		} else if !strings.ContainsFunc(riskNumber.ReplaceAllString(summary, ""), unicode.IsDigit) {
			j.v.unclear[asideNoNumber]++
		}
	}
	for _, item := range j.h.told {
		j.judgeNumbers(item)
	}
	for _, inc := range j.h.incidents {
		j.judgeStory(inc)
	}
	for _, e := range j.t.events {
		if e.fault() && !e.is(faultLogs, faultOutside, faultCron, faultAccepted) {
			j.judgeFirstMention(e)
		}
	}
}

// judgeNumbers 写的错误率、P95、每分钟请求数与真相差一倍以上
func (j *randomJudge) judgeNumbers(item told) {
	inc := j.h.incident(item.incident)
	if inc == nil || item.recovered || !strings.Contains(inc.subject, "/service/") || strings.Contains(item.title, "时的情况") {
		return
	}
	a := j.t.plan.app(inc.name)
	if a == nil || len(a.ops) > 0 || slices.ContainsFunc(j.t.events, func(e *liveEvent) bool { return e.is(faultOneSlow) && e.target == a.name }) {
		return // 真相里只有整个服务的，没有一个接口、一个副本的
	}
	var fail, p95, calls [2]float64 // 最近二十分钟里最低与最高
	list := j.t.between(inc.name, item.at.Add(-20*time.Minute), item.at)
	for i, s := range list {
		low, high := j.t.worst(inc.name, s.at, s.at.Add(time.Second))
		for _, v := range []struct {
			span *[2]float64
			now  float64
		}{{&fail, low}, {&p95, high}, {&calls, s.coming * 60}} {
			if i == 0 {
				v.span[0], v.span[1] = v.now, v.now
			}
			v.span[0], v.span[1] = min(v.span[0], v.now), max(v.span[1], v.now)
		}
	}
	check := func(what string, wrote, slack float64, truth [2]float64) {
		if wrote > truth[1]*ratioOff+slack || wrote*ratioOff < truth[0]-slack {
			j.wrong(textNumber, inc.subject, item.at, "%s 写的 %.3g，真的 %.3g–%.3g：%s；%s", what, wrote, truth[0], truth[1], item.title, j.around(item.at))
		}
	}
	if len(list) == 0 {
		return
	}
	if m := failingText.FindStringSubmatch(item.title); m != nil {
		check("错误率", parseNumber(m[1])/100, 0.01, fail)
	}
	if m := latencyText.FindStringSubmatch(item.title); m != nil && !a.waits { // 等着下游的，真相里没有算下游慢出来的
		wrote := parseNumber(m[1])
		if m[2] == "秒" || m[2] == "s" {
			wrote *= 1000
		}
		check("P95", wrote, 5, p95)
	}
	if m := callsText.FindStringSubmatch(item.title); m != nil && !slices.ContainsFunc(list, func(s truthSample) bool { return s.seen < 1 }) { // 只采了几成的，平台看不到全部
		check("每分钟请求数", parseNumber(m[1]), 5, calls)
	}
}

// judgeStory 一起事件的几条连起来看：好了说没说、开始时刻变没变、刚说好了又说没好
func (j *randomJudge) judgeStory(inc *pastIncident) {
	var items []told
	fired := false
	for _, item := range j.h.told {
		if item.incident == inc.id {
			items = append(items, item)
			fired = fired || !item.recovered
		}
	}
	if !fired {
		return
	}
	recurredBetween := func(from, to time.Time) bool {
		for i, step := range inc.steps {
			if step.Kind == "recurred" && !inc.when[i].Before(from) && !inc.when[i].After(to) {
				return true
			}
		}
		return false
	}
	for i, item := range items[1:] {
		before := items[i]
		if recurredBetween(before.at, item.at) {
			continue
		}
		switch {
		case !before.started.IsZero() && !item.started.IsZero() && before.started.Sub(item.started).Abs() > sameStoryOff:
			j.wrong(textTwoTales, inc.subject, item.at, "开始时刻前一条写 %s，这一条写 %s：%s", spanText(before.started.Sub(j.t.broke)), spanText(item.started.Sub(j.t.broke)), item.title)
		case before.recovered && !item.recovered && item.at.Sub(before.at) < flipFlop && !againWords.MatchString(item.title):
			j.wrong(textTwoTales, inc.subject, item.at, "%s前刚说好了，这一条没说是又出现：%s", spanText(item.at.Sub(before.at)), item.title)
		}
	}
	var good time.Time // 最后一次好了是什么时候
	for i, step := range inc.steps {
		switch step.Kind {
		case "recovery_started":
			good = inc.when[i]
		case "recurred":
			good = time.Time{}
		case "closed_stale":
			return
		}
	}
	last := items[len(items)-1]
	if good.IsZero() || j.t.ended.Sub(good) < recoverySaid || last.recovered || strings.Contains(last.title, "已经自己起来了") { // 那一条自己就说了好了
		return
	}
	for _, item := range j.h.told { // 整组一起说好了的也算
		if item.recovered && item.at.After(last.at) && (item.incident == "" || slices.Contains(item.all, inc.name)) {
			return
		}
	}
	j.wrong(textNoRecover, inc.subject, good, "最后一条是 %s 的：%s", spanText(last.at.Sub(j.t.broke)), last.title)
}

// judgeFirstMention 一件故障，相干的第一条通知里提没提到坏的那个
func (j *randomJudge) judgeFirstMention(e *liveEvent) {
	if apart, _ := j.apart(e); !apart || e.chain > 0 && !e.first {
		return
	}
	own, reach := e.own(j.t), slices.DeleteFunc(e.reach(j.t), func(name string) bool { return name == "logs" })
	for _, item := range j.h.told {
		if item.recovered || item.at.Before(e.from) || item.at.After(e.until(j.t).Add(2*time.Minute)) || !overlap(item.all, reach) {
			continue
		}
		if inc := j.h.incident(item.incident); inc != nil && inc.opened.Before(e.from) {
			return // 接着原来那一起说的，分不清
		}
		if !overlap(item.all, own) {
			j.wrong(textObject, e.target, item.at, "%s；%s", item.title, e)
		}
		severity, _ := summaryOf(item.title)
		if sp := j.obviousSpells(e); len(sp) > 0 && sp[0].name == troubleDown.name && item.at.After(sp[0].from) && severity == "中" {
			j.v.unclear[asideMild]++
		}
		return
	}
}

func (j *randomJudge) judgeLanguage(lang string) {
	for _, item := range j.h.told {
		text := strings.ReplaceAll(incidentURL.ReplaceAllString(item.text, ""), "升级", "") // 维护时段的名字是人起的
		found := simplified.FindString(text)
		if lang == "en" {
			if i := strings.IndexFunc(text, func(c rune) bool { return unicode.Is(unicode.Han, c) }); i >= 0 {
				found = text[i:]
			}
		}
		if found != "" {
			first, _, _ := strings.Cut(text[strings.Index(text, found):], "\n")
			j.wrong(textLanguage, strings.Join(item.names, "、"), item.at, "%s ／ %s", first, item.title)
		}
	}
}

// firstTitles 每起事件第一条通知的标题（看字用）
func (r *randomResult) firstTitles() (lines []string) {
	first := map[string]bool{}
	for _, item := range r.history.told {
		if !first[item.incident] || item.incident == "" {
			lines = append(lines, fmt.Sprintf("%d %s %s", r.plan.seed, spanText(item.at.Sub(r.truth.broke)), item.title))
		}
		first[item.incident] = true
	}
	return lines
}
