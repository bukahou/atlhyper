package query

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/machines/scripts"
	"AtlHyper/model_v3/machine"
)

// scriptViews 一台机器上的脚本；机器上已经没有了的不列。一个都没有看到过时 counts 为 nil
func scriptViews(list []scripts.Script) (views []model.MachineScript, counts *model.MachineScriptCounts) {
	views = []model.MachineScript{}
	for i := range list {
		s := &list[i]
		if s.Gone {
			continue
		}
		v := scriptView(s)
		if counts == nil {
			counts = &model.MachineScriptCounts{}
		}
		if !v.Builtin {
			counts.Own++
		}
		switch v.State {
		case model.ScriptFailed:
			counts.Failed++
		case model.ScriptLate:
			counts.Late++
		}
		views = append(views, v)
	}
	return views, counts
}

func scriptView(s *scripts.Script) model.MachineScript {
	v := model.MachineScript{Kind: s.Kind, Name: s.Name, User: s.Owner, Builtin: s.Builtin, Quiet: s.Quiet, State: model.ScriptNever,
		UsualSeconds: s.UsualSeconds(), Judging: string(s.Judging)}
	if s.Every > 0 {
		every := int64(s.Every.Seconds())
		v.EverySeconds = &every
	}
	if !s.Expected.IsZero() {
		v.ExpectedAt = optionalStamp(&s.Expected)
	}
	finished := s.Finished()
	v.Runs = len(finished)
	for _, r := range finished {
		if r.Result == machine.RunFailed {
			v.Failures++
		}
	}
	if n := len(s.State.Runs); n > 0 {
		last := s.State.Runs[n-1]
		v.LastStartAt, v.Seconds, v.ExitCode = optionalStamp(&last.Start), last.Seconds, last.ExitCode
	}
	v.State = scriptState(s, finished)
	return v
}

func scriptState(s *scripts.Script, finished []scripts.Run) model.ScriptState {
	runs := s.State.Runs
	switch {
	case s.State.Paused:
		return model.ScriptPaused
	case len(finished) > 0 && finished[len(finished)-1].Result == machine.RunFailed:
		return model.ScriptFailed
	case s.Late:
		return model.ScriptLate
	case len(runs) == 0:
		return model.ScriptNever
	case runs[len(runs)-1].Result == machine.RunRunning:
		return model.ScriptRunning
	case len(finished) == 0:
		return model.ScriptUnknown
	}
	return model.ScriptOK
}
