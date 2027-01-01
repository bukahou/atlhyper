package model

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 合成一行的几起：自己第一个，其余去掉重复的、早开始的在前，各写比自己晚多久；有受影响的、共同的入口由它代表的，它是源头
func TestFoldedOf(t *testing.T) {
	at := time.Date(2026, 1, 8, 3, 0, 0, 0, time.UTC)
	ref := func(id string, after time.Duration) aiops.IncidentLinkRef {
		return aiops.IncidentLinkRef{IncidentID: id, Subject: "shop/service/" + id, SubjectType: "service", SubjectNamespace: "shop", SubjectName: id, StartedAt: at.Add(after), What: &aiops.IncidentWhat{Kind: "slow", Services: []string{}}}
	}
	group := func(kind string, representative bool, members ...aiops.IncidentLinkRef) *aiops.IncidentCoGroup {
		return &aiops.IncidentCoGroup{ID: "self", Representative: representative, Size: len(members), Kind: kind, Members: members}
	}
	for _, c := range foldCases(at, ref, group) {
		inc := c.inc
		inc.ID, inc.Subject, inc.SubjectType, inc.SubjectNamespace, inc.SubjectName, inc.StartedAt = "self", "shop/service/self", "service", "shop", "self", at
		got := []string{}
		for _, m := range FoldedOf(&inc) {
			got = append(got, fmt.Sprintf("%s+%d%s", m.SubjectName, m.AfterSeconds, map[bool]string{true: "源头"}[m.Source]))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s：得到 %s，want %s", c.name, strings.Join(got, " "), c.want)
		}
	}
}

type foldCase struct {
	name string
	inc  aiops.Incident
	want string
}

func foldCases(at time.Time, ref func(string, time.Duration) aiops.IncidentLinkRef, group func(string, bool, ...aiops.IncidentLinkRef) *aiops.IncidentCoGroup) []foldCase {
	return []foldCase{
		{"不和别的合成一行", aiops.Incident{}, ""},
		{"组里只有自己", aiops.Incident{CoGroup: group(CoGroupKindSimultaneous, true, ref("self", 0))}, ""},
		{"代表的一组", aiops.Incident{CoGroup: group(CoGroupKindSimultaneous, true, ref("self", 0), ref("c", 90*time.Second), ref("b", 0), ref("early", -time.Minute))}, "self+0 early+0 b+0 c+90"},
		{"不是代表的不列组里的", aiops.Incident{CoGroup: group(CoGroupKindSimultaneous, false, ref("self", 0), ref("b", 0))}, ""},
		{"有受影响的：它是源头", aiops.Incident{Impacted: []aiops.IncidentLinkRef{ref("web", 5*time.Minute), ref("api", 30*time.Second)}}, "self+0源头 api+30 web+300"},
		{"组里的又在受影响的里：只写一次", aiops.Incident{CoGroup: group(CoGroupKindTogether, true, ref("self", 0), ref("b", time.Minute)), Impacted: []aiops.IncidentLinkRef{ref("b", time.Minute), ref("a", time.Minute)}}, "self+0源头 b+60 a+60"},
		{"共同的入口由它代表", aiops.Incident{CoGroup: group(CoGroupKindEntry, true, ref("self", 0), ref("site", 15*time.Second))}, "self+0源头 site+15"},
	}
}
