package atlhyper_master_v2

import (
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

const claimCaseGolden = "testdata/detection_claims.golden"

// claimCause 真相：hit 这几处是同一件事弄坏的；source 源头该写成哪一处（数据库、外部地址），空 = 就是它自己，"?" = 看不出、不该写
type claimCause struct {
	hit    []string
	source string
	// unseen 坏的时候监控数据断着、数据回来时已经好了：不开事件，只要在「监控数据又有了」那一条里提到
	unseen bool
}

// claimCase 一个例子：平台把几处说成几件、说源头是谁、看不见的时候说了什么，对不对
type claimCase struct {
	name  string
	world func(w *sceneWorld)
	play  func(p *detectionPlay)
	// causes 出了哪几件事；calm 什么都没坏，不该开、不该说。都没有 = 只看 check
	causes []claimCause
	calm   bool
	// most 最多该发几条通知（0 = 不看）
	most int
	// check 另外不对的地方，一处一句
	check func(p *detectionPlay, s oneCauseSeen) []string
}

func claimCases() []claimCase { return slices.Concat(joinedCases, blindCases, besideCases) }

// 现在说得对不对，与基准逐行比；「判定」一栏不是「对」的就是现在说错的
func TestClaims(t *testing.T) {
	if withoutRace.Rerun(t, "TestClaims") {
		return
	}
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()
	defer debug.SetGCPercent(debug.SetGCPercent(400))
	cases := claimCases()
	said := make([]string, len(cases))
	t.Run("例子", func(t *testing.T) {
		for i, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				said[i] = c.run(t)
			})
		}
	})
	if t.Failed() {
		return
	}
	wrong := 0
	for _, text := range said {
		if !strings.Contains(text, "判定：对\n") {
			wrong++
		}
	}
	sameAsDetectionGolden(t, fmt.Sprintf("平台说得对不对的例子：%d 个，其中 %d 个现在说得不对（判定写着哪里不对）。真相写在例子里，不照结果改。\n重写：go test ./atlhyper_master_v2 -run TestClaims -update-detection\n\n%s",
		len(cases), wrong, strings.Join(said, "\n")), claimCaseGolden)
}

func (c claimCase) run(t *testing.T) string {
	var s oneCauseSeen
	var more []string
	var worst []*aiops.Incident
	out := playDetection(t, detectionScenario{name: "说得对不对：" + c.name, group: groupTogether, usual: shortUsual, world: c.world, play: func(p *detectionPlay) {
		c.play(p)
		if s, worst = p.seen(), p.worst; worst == nil {
			worst = s.rows
		}
		if c.check != nil {
			more = c.check(p, s)
		}
	}})
	verdicts := append(c.judge(s, worst, out), more...)
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n  判定：%s\n  列表 %d 行，通知 %d 条，自动深入调查 %d 起\n", c.name, strings.Join(append(verdicts, map[bool]string{true: "对"}[len(verdicts) == 0])[:max(len(verdicts), 1)], "；"), len(s.rows), len(s.told), len(s.studied))
	for _, l := range s.told {
		for _, line := range titlesOf(fmt.Sprint(l.detail)) {
			fmt.Fprintf(&b, "    %s %s\n", spanText(l.at.Sub(out.broke)), line)
		}
	}
	return b.String()
}

// titlesOf 一条消息里各件的第一行
func titlesOf(text string) (lines []string) {
	for _, item := range splitMessage(text, time.Time{}, 0, nil) {
		lines = append(lines, item.title)
	}
	return lines
}

func (c claimCase) judge(s oneCauseSeen, worst []*aiops.Incident, out detectionOutcome) (wrong []string) {
	say := func(format string, args ...any) { wrong = append(wrong, fmt.Sprintf(format, args...)) }
	if c.most > 0 && len(s.told) > c.most {
		say("通知 %d 条，最多该 %d 条", len(s.told), c.most)
	}
	if c.calm {
		for _, r := range s.rows {
			say("什么都没坏，却开了 %s", plainSubject(r.Subject))
		}
	}
	bySubject := map[string]string{} // 哪一起 → 说的是谁
	for _, inc := range slices.Concat(out.early, out.incidents) {
		bySubject[inc.id] = inc.subject
	}
	// 它在事件列表的哪一行：自己的工作负载那一起为准，没有时看别的
	rowOf := func(name string) (row string) {
		for _, r := range worst {
			for _, id := range oneRow(r) {
				if subject := bySubject[id]; nameOf(subject) == name {
					if row = r.ID; strings.Contains(subject, "/deployment/") || strings.Contains(subject, "/statefulset/") {
						return row
					}
				}
			}
		}
		return row
	}
	texts := ""
	for _, l := range s.told {
		texts += fmt.Sprint(l.detail)
		for _, item := range splitMessage(fmt.Sprint(l.detail), l.at, 0, nil) {
			if !item.recovered && !out.healed.IsZero() && l.at.After(out.healed.Add(5*time.Minute)) && item.incident != "" {
				say("全都好了 %s之后又发了一条坏的：%s", spanText(l.at.Sub(out.healed)), item.title)
			}
		}
	}
	for i, cause := range c.causes {
		parties := map[string][]string{}
		for _, name := range cause.hit {
			if p := rowOf(name); p == "" && cause.unseen {
			} else if p == "" {
				say("%s 坏了没开事件", name)
			} else {
				parties[p] = append(parties[p], name)
			}
			if !strings.Contains(texts, name) {
				say("%s 坏了，一条都没提到它", name)
			}
		}
		if len(parties) > 1 {
			var groups []string
			for _, names := range parties {
				groups = append(groups, strings.Join(names, "、"))
			}
			slices.Sort(groups)
			say("漏合：同一个原因的列成 %d 件（%s）", len(parties), strings.Join(groups, " ／ "))
		}
		for _, other := range c.causes[i+1:] {
			for _, a := range cause.hit {
				if j := slices.IndexFunc(other.hit, func(b string) bool { return rowOf(a) != "" && rowOf(a) == rowOf(b) }); j >= 0 {
					say("合错：%s 与 %s 是两件事，合成了一件", a, other.hit[j])
					break
				}
			}
		}
		for _, r := range worst {
			if !slices.Contains(cause.hit, nameOf(r.Subject)) {
				continue
			}
			switch got := blamedOn(r); {
			case got == cause.source || cause.source == "?" && got == "":
			case got == "":
				say("%s 的源头是 %s，没写", nameOf(r.Subject), cause.source)
			default:
				say("%s 的源头写成了 %s", nameOf(r.Subject), got)
			}
		}
	}
	slices.Sort(wrong)
	return slices.Compact(wrong)
}

// blamedOn 这一行把源头写成哪个数据库、外部地址；没写为空
func blamedOn(r *aiops.Incident) string {
	switch {
	case r.Blamed != nil:
		return r.Blamed.Name
	case r.CoGroup != nil && r.CoGroup.Shared != nil && r.CoGroup.Shared.Source:
		return r.CoGroup.Shared.Name
	}
	return ""
}
