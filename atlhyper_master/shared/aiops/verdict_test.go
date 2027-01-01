package aiops

import "testing"

func ip(n int) *int { return &n }

// 结论模板：按证据、成员数、影响数字选；页面只取模板
func TestVerdictOf(t *testing.T) {
	base := func(h *IncidentHeadline, subject string, imp IncidentImpact) *IncidentDetail {
		d := &IncidentDetail{Headline: h, Impact: imp, EvidenceStatus: EvidenceRecorded}
		d.SubjectType = subject
		return d
	}
	cases := []struct {
		name   string
		d      *IncidentDetail
		tpl    string
		suffix string
		noun   string
	}{
		{"改版前", &IncidentDetail{EvidenceStatus: EvidenceNotRecorded}, VerdictLegacy, "", ""},
		{"只有依赖传播", &IncidentDetail{EvidenceStatus: EvidencePropagationOnly}, VerdictNone, "", ""},
		{"工作负载不可用 60%", base(&IncidentHeadline{Signal: SignalWorkloadUnavailable, Reason: "60"}, "deployment", IncidentImpact{}), VerdictWorkloadUnavailable, "", ""},
		{"工作负载不可用、没有比例", base(&IncidentHeadline{Signal: SignalWorkloadUnavailable}, "deployment", IncidentImpact{}), VerdictWorkloadUnavailableNoPercent, "", ""},
		{"一个成员", base(&IncidentHeadline{Signal: SignalContainerCrash, AffectedMembers: 1, TotalMembers: 1}, "pod", IncidentImpact{}), VerdictSingle, "", "member"},
		{"全部 Pod、一个可用副本都没有", base(&IncidentHeadline{Signal: SignalContainerCrash, AffectedMembers: 3, TotalMembers: 3}, "deployment",
			IncidentImpact{DesiredReplicas: ip(3), AvailableReplicas: ip(0)}), VerdictAllMembers, VerdictSuffixNoAvailableReplicas, "pod"},
		{"部分 Pod、证据里记的不可用比例", base(&IncidentHeadline{Signal: SignalNotReady, AffectedMembers: 1, TotalMembers: 3, UnavailablePercent: ip(33)}, "statefulset",
			IncidentImpact{DesiredReplicas: ip(3), AvailableReplicas: ip(2)}), VerdictSomeMembers, VerdictSuffixUnavailablePercent, "pod"},
		{"定时任务的两个 Job 里一个失败：成员是 Job 不是 Pod", base(&IncidentHeadline{Signal: SignalJobFailed, Reason: "BackoffLimitExceeded", AffectedMembers: 1, TotalMembers: 2}, "cronjob",
			IncidentImpact{}), VerdictSomeMembers, "", "member"},
		{"对象已删除、比例 100%", base(&IncidentHeadline{Signal: SignalContainerCrash, AffectedMembers: 2, TotalMembers: 2, UnavailablePercent: ip(100)}, "deployment",
			IncidentImpact{}), VerdictAllMembers, VerdictSuffixNoAvailableReplicas, "pod"},
	}
	for _, c := range cases {
		v := VerdictOf(c.d)
		if v.Template != c.tpl || v.Suffix != c.suffix || v.MemberNoun != c.noun {
			t.Errorf("%s：%+v", c.name, v)
		}
	}
	if v := VerdictOf(cases[2].d); v.Percent == nil || *v.Percent != 60 {
		t.Errorf("不可用比例：%+v", v.Percent)
	}
}

func TestMemberStatusTone(t *testing.T) {
	for _, c := range []struct {
		present bool
		status  string
		want    string
	}{{true, "Running", MemberToneOK}, {true, "True", MemberToneOK}, {true, "Pending", MemberTonePending}, {true, "CrashLoopBackOff", MemberToneBad},
		{true, "False", MemberToneBad}, {true, "", ""}, {false, "Running", ""}} {
		if got := MemberStatusTone(c.present, c.status); got != c.want {
			t.Errorf("%v %q：%q", c.present, c.status, got)
		}
	}
}
