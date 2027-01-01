package scenarios

import (
	"cmp"
	"flag"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	randomGolden = "testdata/detection_random.golden"
	// randomFixed 平时放的一小批：从三百个里挑的，各种不该有的表现都有，也有全对的
	randomFixed = "3,5,24,82,121,141,180,203,206,217,230,300"
)

var (
	// randomSeeds 放哪几个种子（「1-300」或「17」），打出每一处不该有的表现，不与基准比
	randomSeeds = flag.String("seeds", "", "随机情形放哪几个种子，如 1-300；空 = 固定的一小批，与基准比")
	// randomOnly 与 -seeds 一起用：只看这一种不该有的表现
	randomOnly = flag.String("wrong", "", "只列写着这几个字的（哪种表现、说的是谁、说明里都算）")
	// shrinkRandom 与 -seeds、-wrong 一起用：去掉不相干的事与服务，缩到还能重现的最小剧本
	shrinkRandom = flag.Bool("shrink", false, "把剧本缩到还能重现的最小")
	twiceRandom  = flag.Bool("twice", false, "每个种子放两遍，比结果是不是逐字相同")
	showRandom   = flag.Bool("show", false, "打出剧本与平台做了什么")
	// randomLanguage 通知用哪种语言写（ja、en；空 = 中文）；randomTexts 前一万个也判通知的字
	randomLanguage = flag.String("language", "", "情形里的通知用哪种语言写")
	randomTexts    = flag.Bool("texts", false, "前一万个种子也判通知的字")
)

// randomResult 一个种子放完的结果
type randomResult struct {
	plan    *randomPlan
	verdict *randomVerdict
	played  string
	history *randomHistory
	truth   *randomTruth
}

func runRandom(t *testing.T, plan *randomPlan) *randomResult {
	truth, lines := playRandom(t, plan)
	h := newRandomHistory(plan, lines)
	return &randomResult{plan, judgeRandom(truth, h), playedText(truth.broke, lines), h, truth}
}

// 随机的集群、随机的流量、随机的故障与正常变化，大量地放，找平台不该有的表现（detection_random_limits_test.go）。
// 平时只放固定的一小批，与基准逐行比；放一大批：go test ./atlhyper_master/scenarios -run TestRandomScenarios -seeds 1-300 -v
func TestRandomScenarios(t *testing.T) {
	if withoutRace.Rerun(t, "TestRandomScenarios") {
		return
	}
	results := playSeeds(t, seedRange(t, cmp.Or(*randomSeeds, randomFixed)), slowestStep())
	if t.Failed() {
		return
	}
	var timings []timed
	for _, r := range results {
		timings = append(timings, timedRandom(r)...)
	}
	saveTiming(t, timings)
	board := randomBoard(results, *randomSeeds == "")
	if *randomSeeds != "" {
		t.Log("\n" + board)
		return
	}
	sameAsDetectionGolden(t, board, randomGolden)
}

// playSeeds 放这几个种子，按给的先后回来；没动静的一段隔 quiet 一份快照
func playSeeds(t *testing.T, seeds []uint64, quiet time.Duration) []*randomResult {
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()
	defer debug.SetGCPercent(debug.SetGCPercent(400))
	results := make([]*randomResult, len(seeds))
	t.Run("play", func(t *testing.T) {
		for i, seed := range seeds {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				plan := newRandomPlan(seed)
				if plan.quiet = quiet; seed > lastMoreSeed { // 都从头到尾十秒一份
					plan.quiet = liveStep
				}
				if *randomClock != 0 {
					plan.skew = *randomClock
				}
				if *shrinkRandom {
					plan = shrinkPlan(t, plan, *randomOnly)
				}
				results[i] = runRandom(t, plan)
				if *twiceRandom {
					if again := runRandom(t, plan); again.played != results[i].played {
						results[i].verdict.findings = append(results[i].verdict.findings, finding{wrongUnstable, "", 0, firstDifference(results[i].played, again.played)})
					}
				}
				if *showRandom {
					t.Log("\n" + results[i].show())
				}
			})
		}
	})
	return results
}

func seedRange(t *testing.T, text string) (seeds []uint64) {
	for part := range strings.SplitSeq(text, ",") {
		var from, to uint64
		switch n, _ := fmt.Sscanf(part, "%d-%d", &from, &to); n {
		case 1:
			to = from
		case 0:
			t.Fatalf("看不懂 -seeds %s", text)
		}
		for s := from; s <= to; s++ {
			seeds = append(seeds, s)
		}
	}
	return seeds
}

func firstDifference(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return x[i] + " ／ " + y[i]
		}
	}
	return "长短不同"
}

// show 剧本与平台做了什么
func (r *randomResult) show() string {
	var b strings.Builder
	b.WriteString(r.plan.describe())
	b.WriteString("平台开的：\n")
	out := detectionOutcome{broke: r.truth.broke}
	for _, inc := range r.history.incidents {
		one := &openedIncident{subject: inc.subject, severity: inc.severityAt(r.truth.ended), at: inc.opened, expected: inc.expected}
		for i, step := range inc.steps {
			switch step.Kind {
			case "escalated":
				one.escalated = true
			case "recovery_started":
				one.recovered = append(one.recovered, inc.when[i])
			case "recurred":
				one.recurred++
			case "expected_overdue":
				one.overdue = inc.when[i]
			case "closed_stale":
				one.lost = inc.when[i]
			}
		}
		fmt.Fprintf(&b, "  %s\n", describeIncident(one, out))
		if *traceRisks {
			for i, step := range inc.steps {
				fmt.Fprintf(&b, "    %s %s %s 风险 %.2f 开始于 %s %s\n", spanText(inc.when[i].Sub(r.truth.broke)), step.Kind, step.Severity, step.RFinal, spanText(step.EpisodeStartedAt.Sub(r.truth.broke)), problemOf(&pastIncident{steps: inc.steps[i : i+1]}))
			}
		}
	}
	b.WriteString("归到谁下面：\n")
	for _, l := range r.history.links {
		if inc, root := r.history.incident(l.id), r.history.incident(l.with); inc != nil && root != nil {
			fmt.Fprintf(&b, "  %s %s ← %s\n", spanText(l.at.Sub(r.truth.broke)), inc.subject, root.subject)
		} else if inc != nil {
			fmt.Fprintf(&b, "  %s %s 解除\n", spanText(l.at.Sub(r.truth.broke)), inc.subject)
		}
	}
	for _, g := range r.history.groups {
		if inc, first := r.history.incident(g.id), r.history.incident(g.with); inc != nil && first != nil {
			fmt.Fprintf(&b, "  %s %s 与 %s 同组\n", spanText(g.at.Sub(r.truth.broke)), inc.subject, first.subject)
		}
	}
	b.WriteString("发的通知：\n")
	for _, item := range r.history.told {
		mark := ""
		if item.recovered {
			mark = "（恢复）"
		}
		fmt.Fprintf(&b, "  %s #%d %s%s\n", spanText(item.at.Sub(r.truth.broke)), item.message, item.title, mark)
	}
	return b.String()
}

// randomBoard 各种表现占几成，与每个种子各有哪些
func randomBoard(results []*randomResult, golden bool) string {
	var b strings.Builder
	bySeed, total, unclear := map[string]int{}, map[string]int{}, map[string]int{}
	var faults, obvious, incidents, messages, clean, all int
	for _, r := range results {
		if r == nil {
			continue
		}
		all++
		v := r.verdict
		faults, obvious, incidents, messages = faults+v.faults, obvious+v.obvious, incidents+v.incidents, messages+v.messages
		if len(v.findings) == 0 {
			clean++
		}
		for _, kind := range v.kinds() {
			bySeed[kind]++
		}
		for _, f := range v.findings {
			total[f.wrong]++
		}
		for kind, n := range v.unclear {
			unclear[kind] += n
		}
	}
	if golden {
		b.WriteString("随机情形的一小批。门槛在 detection_random_limits_test.go；改了检测之后变了，对着看是变好还是变坏。\n重写：go test ./atlhyper_master/scenarios -run TestRandomScenarios -update-detection\n\n")
	}
	fmt.Fprintf(&b, "%d 个种子，%d 个没有不该有的表现；安排了 %d 件故障，其中明显的 %d 处；开了 %d 起，发了 %d 条通知\n", all, clean, faults, obvious, incidents, messages)
	kinds := []string{wrongFalse, wrongFalseTold, wrongMissed, wrongLate, wrongSilent, wrongToldLate, wrongFalseClear, wrongNoClear, wrongNoisy, wrongSplit, wrongRoot, wrongMerged, wrongStart, wrongLasts, wrongNumber, wrongUnstable}
	if *randomTexts || slices.ContainsFunc(results, func(r *randomResult) bool { return r != nil && r.plan.theme != "" }) {
		kinds = append(kinds, moreWrongs...)
		b.WriteString(moreBoard(results))
	}
	if slices.ContainsFunc(results, func(r *randomResult) bool { return r != nil && r.plan.seed > lastMoreSeed }) {
		kinds = append(kinds, claimWrongs...)
		b.WriteString(claimBoard(results))
	}
	for _, kind := range kinds {
		fmt.Fprintf(&b, "%s：%d 个种子（%.0f%%），%d 处\n", kind, bySeed[kind], 100*float64(bySeed[kind])/float64(max(all, 1)), total[kind])
	}
	var asides []string
	for kind, n := range unclear {
		asides = append(asides, fmt.Sprintf("%s %d", kind, n))
	}
	slices.Sort(asides)
	fmt.Fprintf(&b, "说不清、不判的：%s\n", strings.Join(asides, "；"))
	for _, r := range results {
		if r == nil {
			continue
		}
		if golden {
			fmt.Fprintf(&b, "\n种子 %d：%d 件故障，%d 处明显；开了 %d 起，%d 条通知\n", r.plan.seed, r.verdict.faults, r.verdict.obvious, r.verdict.incidents, r.verdict.messages)
		}
		for _, f := range r.verdict.findings {
			if !f.says(*randomOnly) {
				continue
			}
			detail := f.detail
			if golden { // 前后排了什么留给单看一个种子的时候
				detail, _, _ = strings.Cut(detail, "；前后")
				fmt.Fprintf(&b, "  %s：%s %s，%s\n", f.wrong, f.about, spanText(f.at), detail)
				continue
			}
			fmt.Fprintf(&b, "%d\t%s\t%s\t%s\t%s\n", r.plan.seed, f.wrong, f.about, spanText(f.at), detail)
		}
	}
	return b.String()
}

// shrinkPlan 一件件去掉事、一个个去掉服务与副本，还有同一种表现就留着去掉后的
func shrinkPlan(t *testing.T, plan *randomPlan, wrong string) *randomPlan {
	still := func(p *randomPlan) bool {
		return slices.ContainsFunc(runRandom(t, p).verdict.findings, func(f finding) bool { return f.says(wrong) })
	}
	if !still(plan) {
		return plan
	}
	try := func(change func(p *randomPlan)) {
		smaller := *plan
		smaller.apps, smaller.events, smaller.crons = slices.Clone(plan.apps), slices.Clone(plan.events), slices.Clone(plan.crons)
		change(&smaller)
		if still(&smaller) {
			plan = &smaller
		}
	}
	for i := len(plan.events) - 1; i >= 0; i-- {
		try(func(p *randomPlan) { p.events = slices.Delete(p.events, i, i+1) })
	}
	for i := len(plan.apps) - 1; i >= 0 && len(plan.apps) > 1; i-- {
		if slices.ContainsFunc(plan.events, func(e randomEvent) bool {
			return e.target == plan.apps[i].name || slices.Contains(e.also, plan.apps[i].name)
		}) {
			continue
		}
		try(func(p *randomPlan) { p.apps = slices.Delete(p.apps, i, i+1) })
	}
	if len(plan.crons) > 0 {
		try(func(p *randomPlan) { p.crons = nil })
	}
	if n := len(plan.events); n > 0 { // 后面没事的一段也去掉
		try(func(p *randomPlan) { p.lasts = min(p.lasts, p.events[n-1].ends(p)+100*time.Minute) })
	}
	return plan
}
