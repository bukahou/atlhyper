package alert

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/wording"
)

// scriptTitle 机器上的脚本失败了、没按时跑
func scriptTitle(a Alert, check string) (string, map[string]string) {
	params := map[string]string{"machine": a.Details[DetailScriptMachine], "script": a.Details[DetailScript]}
	if check == aiops.DetectorScriptLate {
		return TitleScriptLate, params
	}
	params["exitCode"] = a.Details[DetailScriptExit]
	return TitleScriptFailed, params
}

// script 说的是机器上的脚本时给出是哪一个、怎样了；别的为 nil
func (f *SummaryFacts) script() *aiops.ScriptTrouble {
	if f.Detector == nil || f.Detector.Key != aiops.DetectorScriptFailed && f.Detector.Key != aiops.DetectorScriptLate {
		return nil
	}
	if f.Detector.Script == nil { // 主控重启之后、关闭时：只知道是哪一个
		machine, script := aiops.SplitMachineItem(f.Detector.Target)
		return &aiops.ScriptTrouble{Machine: machine, Script: script}
	}
	return f.Detector.Script
}

// scriptNow 什么时候跑的、用了多久、几次里失败几次；没按时跑的写平时多久一次、上一次什么时候
func (f *SummaryFacts) scriptNow(c *wording.Copy, s *aiops.ScriptTrouble) string {
	t := &c.Script
	if f.Detector.Key == aiops.DetectorScriptLate {
		every, last, soFar := "", "", ""
		if s.EverySeconds > 0 {
			every = wording.Fill(t.Every, "time", c.Duration(seconds(s.EverySeconds)))
		}
		if !s.LastAt.IsZero() {
			last = wording.Fill(t.LastAt, "at", s.LastAt.Format(wording.ShortTime))
			if f.At.After(s.LastAt) {
				soFar = wording.Fill(t.SoFar, "time", c.Duration(f.At.Sub(s.LastAt)))
			}
		}
		return joined(c, every, last, soFar)
	}
	at, took, often := "", "", ""
	if !s.LastAt.IsZero() {
		at = wording.Fill(t.RanAt, "at", s.LastAt.Format(wording.ShortTime))
	}
	switch {
	case s.Seconds != nil && s.UsualSeconds != nil:
		took = wording.Fill(t.TookUsual, "time", howLong(c, *s.Seconds), "usual", howLong(c, *s.UsualSeconds))
	case s.Seconds != nil:
		took = wording.Fill(t.Took, "time", howLong(c, *s.Seconds))
	}
	switch {
	case s.Runs < 2:
	case s.Failures == 1:
		often = wording.Fill(t.FirstTime, "n", s.Runs)
	default:
		often = wording.Fill(t.Often, "n", s.Runs, "k", s.Failures)
	}
	return joined(c, at, took, often)
}

// scriptOver 好了，或不是因为跑好了才结束的
func (f *SummaryFacts) scriptOver(c *wording.Copy, s *aiops.ScriptTrouble) string {
	switch {
	case s.Over == aiops.ScriptOverQuiet:
		return c.Script.Quiet
	case s.Over == aiops.ScriptOverGone:
		return c.Script.Gone
	case f.Detector.Key == aiops.DetectorScriptLate:
		return c.Script.RanAgain
	}
	return c.Script.Again
}

// howLong 用了多久；不到一分钟的写到秒
func howLong(c *wording.Copy, n int64) string {
	if n < 60 {
		return wording.Fill(c.Script.Seconds, "n", n)
	}
	return c.Duration(seconds(n))
}

func seconds(n int64) time.Duration { return time.Duration(n) * time.Second }
