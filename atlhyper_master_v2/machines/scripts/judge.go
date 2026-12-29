package scripts

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/machine"
)

// minUsual 成功过几次才说平时用多久
const minUsual = 3

// Item 它在那台机器上怎么叫
func (s *Script) Item() string {
	return aiops.ScriptItem(s.Name, s.Owner, s.Kind == string(machine.ScriptTimer))
}

// Finished 跑完、知道结果的那几次
func (s *Script) Finished() []Run {
	return slices.DeleteFunc(slices.Clone(s.State.Runs), func(r Run) bool { return r.Result != machine.RunOK && r.Result != machine.RunFailed })
}

// UsualSeconds 平时成功的用多久（中位数）；说不出来时为 nil
func (s *Script) UsualSeconds() *int64 {
	var took []int64
	for _, r := range s.State.Runs {
		if r.Result == machine.RunOK && r.Seconds != nil {
			took = append(took, *r.Seconds)
		}
	}
	if len(took) < minUsual {
		return nil
	}
	slices.Sort(took)
	return &took[len(took)/2]
}

// trouble 这个脚本现在的事：失败了、没按时跑。since 之前跑的不说：机器接进来之前就失败着的，在页面上看得到
func (s *Script) trouble(since time.Time) (failed, late *aiops.ScriptTrouble) {
	finished := s.Finished()
	if n := len(finished); n > 0 && finished[n-1].Result == machine.RunFailed && !finished[n-1].Start.Before(since) {
		last := finished[n-1]
		failed = &aiops.ScriptTrouble{Script: s.Item(), Since: last.Start, LastAt: last.Start, ExitCode: last.ExitCode, Seconds: last.Seconds, UsualSeconds: s.UsualSeconds(), Runs: n}
		for i := n - 1; i >= 0 && finished[i].Result == machine.RunFailed; i-- {
			failed.Since = finished[i].Start
		}
		for _, r := range finished {
			if r.Result == machine.RunFailed {
				failed.Failures++
			}
		}
	}
	if s.Late {
		late = &aiops.ScriptTrouble{Script: s.Item(), Since: s.Expected, LastAt: s.State.Runs[len(s.State.Runs)-1].Start, EverySeconds: int64(max(s.Every.Round(time.Minute), time.Minute).Seconds())}
	}
	return failed, late
}

// Now 一台机器上现在的几件事
type Now struct {
	Failed, Late []*aiops.ScriptTrouble
	scripts      []Script
}

// Now since 是机器登记的时刻
func (b *Book) Now(ctx context.Context, machineID string, since time.Time) Now {
	out := Now{scripts: b.Of(ctx, machineID)}
	for i := range out.scripts {
		s := &out.scripts[i]
		if s.Quiet || s.State.Paused || s.Judging == JudgingNoReading {
			continue
		}
		failed, late := s.trouble(since)
		if failed != nil {
			out.Failed = append(out.Failed, failed)
		}
		if late != nil {
			out.Late = append(out.Late, late)
		}
	}
	return out
}

// Over 之前有事、现在没有了的那个脚本是为什么：aiops.ScriptOver*，跑好了的为空；现在说不出它怎样时 known 为假
func (n Now) Over(item string) (over string, known bool) {
	for i := range n.scripts {
		s := &n.scripts[i]
		if s.Item() != item {
			continue
		}
		switch {
		case s.Quiet:
			return aiops.ScriptOverQuiet, true
		case s.Gone, s.State.Paused:
			return aiops.ScriptOverGone, true
		}
		return "", s.Judging != JudgingNoReading
	}
	return aiops.ScriptOverGone, len(n.scripts) > 0
}
