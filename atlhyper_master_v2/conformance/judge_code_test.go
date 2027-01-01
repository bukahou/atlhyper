package conformance

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

func codeOf(repoBasis string, revBases ...string) *model.ServiceCodeSource {
	c := &model.ServiceCodeSource{RepoBasis: repoBasis}
	for _, b := range revBases {
		c.Live.Revisions = append(c.Live.Revisions, model.CodeLiveRevision{Revision: "0123456", Basis: b})
	}
	return c
}

// 代码来源一项：应用按标准报清楚（镜像标注或 vcs.* 资源属性）= 有；只靠登记 = registered（仍算缺，写明登记补上了）；
// 报了一样 = partial；都没有 = 缺。缺的写出该报的标准名、受影响的功能
func TestJudge_CodeSource(t *testing.T) {
	bare := baseService()
	bare.ResourceKeys = slices.DeleteFunc(slices.Clone(bare.ResourceKeys), func(k string) bool { return k == "vcs.repository.url.full" || k == "vcs.ref.head.revision" })
	cases := []struct {
		name   string
		sc     apm.ServiceConformance
		code   *model.ServiceCodeSource
		state  string
		grade  string
		seen   []string
		notes  []string
		wanted int
	}{
		{"资源属性（不知道代码来源）", baseService(), nil, "present", "ok", []string{"vcs.ref.head.revision", "vcs.repository.url.full"}, nil, 0},
		{"旧名的提交属性", withResourceKeys(bare, "vcs.repository.url.full", "vcs.repository.ref.revision"), nil, "present", "ok", []string{"vcs.repository.ref.revision", "vcs.repository.url.full"}, nil, 0},
		{"镜像标注", bare, codeOf("image", "image"), "present", "ok", []string{ociRevisionName, ociSourceName}, nil, 0},
		{"只靠登记", bare, codeOf("registration", "version"), "registered", "missing", nil, []string{"revision_from_version", "code_registered"}, 4},
		{"仓库有、提交取自版本号", bare, codeOf("image", "version"), "partial", "missing", []string{ociSourceName}, []string{"revision_from_version"}, 2},
		{"都没有", bare, codeOf(""), "missing", "missing", nil, nil, 4},
	}
	for _, c := range cases {
		it := itemOf(t, JudgeWithCode(&c.sc, c.code), codeSourceKey)
		var notes []string
		for _, n := range it.Notes {
			notes = append(notes, n.Code)
		}
		if it.State != c.state || it.Grade != c.grade || !slices.Equal(it.Seen, orEmpty(c.seen)) || !slices.Equal(notes, c.notes) || len(it.Wanted) != c.wanted {
			t.Errorf("%s：%+v", c.name, it)
		}
		if (it.Grade == "missing") != slices.Contains(it.Affects, "code_locate") {
			t.Errorf("%s：缺时才影响定位到代码：%v", c.name, it.Affects)
		}
	}
}

func withResourceKeys(s apm.ServiceConformance, keys ...string) apm.ServiceConformance {
	s.ResourceKeys = append(slices.Clone(s.ResourceKeys), keys...)
	return s
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
