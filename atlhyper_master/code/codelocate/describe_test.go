package codelocate

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codelocate/origin"
	"AtlHyper/atlhyper_master/shared/model"
)

// 几行话：定位到行、只有候选、定位不到、读不了的仓库不写名字；⛔ 不含代码内容
func TestDescribeForModel(t *testing.T) {
	tokyo := time.FixedZone("JST", 9*3600)
	gap := int64(120)
	located := &model.ErrorCodeView{
		Source: model.CodeSourceRef{Repo: "example-org/example-repo", Short: "3333333", RepoBasis: "image", RevisionBasis: "image", SampleRevision: model.CodeSampleRevHistory},
		Method: model.CodeMethodStack, Precision: model.CodePrecisionLine, Reasons: []string{model.CodeLocNoLogLocation},
		Primary: &model.ErrorCodePrimary{RepoPath: "internal/checkout/api.go", Line: 188, Function: "checkout.Pay"},
		Origin: model.CodeOrigin{Verdict: origin.VerdictIntroduced, Reasons: []string{},
			LastChange: &model.CodeCommitRef{Short: "2222222", Title: "改结算", At: "2026-12-18T01:00:00Z"},
			LiveSince:  &model.CodeLiveSince{Basis: origin.LiveHistory, At: "2026-12-18T02:00:00Z", Revision: "2222222"},
			FirstSeen:  &model.CodeFirstSeen{At: "2026-12-18T02:02:00Z", Basis: "error_group"}, GapSeconds: &gap,
			ReleasesBefore: []model.CodeReleaseNear{{At: "2026-12-18T02:00:00Z", FromRevision: "1111111", ToRevision: "2222222", Compared: true, Commits: 3, TouchedStackFiles: []string{"internal/checkout/api.go"}}}},
	}
	got := strings.Join(DescribeForModel(located, tokyo), "\n")
	for _, want := range []string{"example-org/example-repo @ 3333333", "镜像标注", "按那时在线的版本", "internal/checkout/api.go:188（checkout.Pay）", "到行",
		"新引入", "2222222", "2026-12-18T11:00:00+09:00 开始运行", "上线后 2m0s", "带进 3 个提交，改了栈上的 internal/checkout/api.go"} {
		if !strings.Contains(got, want) {
			t.Errorf("定位到行缺「%s」：\n%s", want, got)
		}
	}
	if strings.Contains(got, "日志没带源码位置") {
		t.Errorf("定位到了时不再列退到下一步的原因：\n%s", got)
	}

	cand := &model.ErrorCodeView{Source: model.CodeSourceRef{Repo: "example-org/example-repo", Short: "3333333"}, Method: model.CodeMethodSearch, Precision: model.CodePrecisionCandidates,
		Candidates: []model.CodeCandidate{{RepoPath: "internal/checkout/routes.go"}}, Origin: model.CodeOrigin{Verdict: origin.VerdictUnknown, Reasons: []string{origin.ReasonLocationNotPrecise}}}
	got = strings.Join(DescribeForModel(cand, nil), "\n")
	if !strings.Contains(got, "只有候选：internal/checkout/routes.go") || !strings.Contains(got, "判断不了（位置只有候选或只到函数") {
		t.Errorf("只有候选：\n%s", got)
	}

	failed := &model.ErrorCodeView{Source: model.CodeSourceRef{Repo: "example-org/private"}, Method: model.CodeMethodNone, Reasons: []string{model.CodeLocRepoNotReadable},
		Origin: model.CodeOrigin{Verdict: origin.VerdictUnknown, Reasons: []string{model.CodeLocRepoNotReadable}}}
	got = strings.Join(DescribeForModel(failed, nil), "\n")
	if strings.Contains(got, "example-org/private") || !strings.Contains(got, "定位不到出错的代码：仓库读不了") {
		t.Errorf("读不了的仓库：\n%s", got)
	}
}
