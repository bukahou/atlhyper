package codelocate

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate/origin"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// blameHost 记下按行追溯用的是哪个提交
type blameHost struct {
	*fakeHost
	blamed []string
}

func (h *blameHost) Blame(ctx context.Context, repo, sha, path string) ([]codehost.BlameRange, error) {
	h.blamed = append(h.blamed, sha)
	return h.fakeHost.Blame(ctx, repo, sha, path)
}

// 版本历史：shaOld 在线 [tHist, tHist+49h]，shaLive 从 tHist+48h 起（中间一小时两个都在线：滚动发布）
func rollingHistory() fakeHistory {
	return fakeHistory{
		{Container: "app", Digest: digB, ImageRef: "ghcr.io/example-org/checkout:dev-1111111", FirstSeen: tHist, LastSeen: tHist.Add(49 * time.Hour)},
		{Container: "app", Digest: digA, ImageRef: "ghcr.io/example-org/checkout:dev-3333333", FirstSeen: tHist.Add(48 * time.Hour), LastSeen: tHist.Add(9 * 24 * time.Hour)},
	}
}

func sampleHost() *blameHost {
	return &blameHost{fakeHost: &fakeHost{order: []string{shaOld, shaChange, shaLive}, tree: []string{"internal/checkout/api.go"},
		blame: map[string][]codehost.BlameRange{"internal/checkout/api.go": {{StartLine: 1, EndLine: 100, Commit: codehost.Commit{SHA: shaChange, Date: tHist.Add(-time.Hour)}}}}}}
}

func sampleEvidence(pod string, at time.Time, version string) errorgroups.CodeEvidence {
	return errorgroups.CodeEvidence{Namespace: "shop", Service: "checkout", Environment: "dev", FirstSeen: at,
		Samples: []apm.ErrorSample{{Pod: pod, Timestamp: at, Version: version, Stacktrace: "…"}},
		Stack:   &model.ErrorStack{Frames: []model.ErrorStackFrame{{Function: "example.com/shop/internal/checkout.Pay", File: "/src/internal/checkout/api.go", Line: 42}}}, StackSample: 0}
}

// 出错的样例跑的是哪个提交（定位与按行追溯都用它）：Pod 还在 → 它的；Pod 不在 → 样例那一刻版本历史里在线的；
// 滚动发布中按 service.version 认；都不行 → 退回现在线上的并写明
func TestLocateError_SampleRevision(t *testing.T) {
	cases := []struct {
		name      string
		pod       string
		at        time.Time
		version   string
		wantSHA   string
		wantHow   string
		wantNote  bool // 定位原因里有 sample_revision_unknown
		wantJudge bool // 新旧判断给的是 revision_unknown
	}{
		{"Pod 还在：它跑的提交", pod(), tHist.Add(50 * time.Hour), "", shaLive, model.CodeSampleRevPod, false, false},
		{"Pod 不在、样例那一刻只有一个版本在线", "checkout-0-gone", tHist.Add(time.Hour), "", shaOld, model.CodeSampleRevHistory, false, false},
		{"Pod 不在、滚动发布中按 service.version（镜像标签）认出", "checkout-0-gone", tHist.Add(48*time.Hour + 30*time.Minute), "dev-1111111", shaOld, model.CodeSampleRevVersion, false, false},
		{"滚动发布中按版本号末尾的提交号认出", "checkout-0-gone", tHist.Add(48*time.Hour + 30*time.Minute), "1.4.0-3333333@sha256:00", shaLive, model.CodeSampleRevVersion, false, false},
		{"滚动发布中、样例没有版本号：退回现在线上的并写明", "checkout-0-gone", tHist.Add(48*time.Hour + 30*time.Minute), "", shaLive, model.CodeSampleRevUnknown, true, true},
		{"样例早于版本历史：退回现在线上的并写明", "checkout-0-gone", tHist.Add(-24 * time.Hour), "", shaLive, model.CodeSampleRevUnknown, true, true},
	}
	for _, c := range cases {
		host := sampleHost()
		v := locate(t, locateFixture(host, sampleEvidence(c.pod, c.at, c.version), rollingHistory()), true)
		if v.Source.Revision != c.wantSHA || v.Source.SampleRevision != c.wantHow {
			t.Errorf("%s：提交 %s 依据 %q", c.name, v.Source.Short, v.Source.SampleRevision)
			continue
		}
		if v.Primary == nil || v.Primary.RepoPath != "internal/checkout/api.go" || v.Primary.URL == "" || !strings.Contains(v.Primary.URL, c.wantSHA) {
			t.Errorf("%s：主位置 %+v", c.name, v.Primary)
		}
		if got := slices.Contains(v.Reasons, model.CodeLocSampleRevisionUnknown); got != c.wantNote {
			t.Errorf("%s：定位原因 %v", c.name, v.Reasons)
		}
		if got := slices.Equal(v.Origin.Reasons, []string{origin.ReasonRevisionUnknown}); got != c.wantJudge {
			t.Errorf("%s：新旧判断 %s %v", c.name, v.Origin.Verdict, v.Origin.Reasons)
		}
		if !c.wantJudge && (len(host.blamed) == 0 || host.blamed[0] != c.wantSHA) {
			t.Errorf("%s：按行追溯用的提交 %v", c.name, host.blamed)
		}
	}
}

// 按路由搜到的只有测试文件：不当成候选，原因写「搜到的都是测试」；阳性对照：测试与正式文件都有时只留正式的
func TestLocateError_SearchSkipsTests(t *testing.T) {
	ev := errorgroups.CodeEvidence{Namespace: "shop", Service: "checkout", Environment: "dev", FirstSeen: tHist, StackSample: -1,
		Samples: []apm.ErrorSample{{Pod: pod(), Route: "/orders/{id}"}}}
	host := &fakeHost{order: []string{shaOld, shaLive}, tree: []string{"internal/checkout/routes_test.go", "web/routes.spec.ts", "internal/checkout/routes.go"},
		search: []codehost.CodeSearchResult{{Path: "internal/checkout/routes_test.go"}, {Path: "web/routes.spec.ts"}}}
	v := locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Method != model.CodeMethodNone || len(v.Candidates) != 0 || !slices.Contains(v.Reasons, model.CodeLocSearchOnlyTests) || slices.Contains(v.Reasons, model.CodeLocSearchNoMatch) {
		t.Errorf("只搜到测试：%+v", v)
	}
	host.search = append(host.search, codehost.CodeSearchResult{Path: "internal/checkout/routes.go"})
	v = locate(t, locateFixture(host, ev, twoReleases()), true)
	if len(v.Candidates) != 1 || v.Candidates[0].RepoPath != "internal/checkout/routes.go" {
		t.Errorf("测试与正式文件都有：%+v", v.Candidates)
	}
}

// 定位整个失败时，新旧判断带出定位的原因（没有代码来源、没有样例）；只有候选时才写「只有候选或只到函数」
func TestLocateError_OriginCarriesLocateReasons(t *testing.T) {
	ev := stackEvidence(tHist, model.ErrorStackFrame{Function: "shop.F", File: "/app/x/y.go", Line: 1})
	l := locateFixture(&fakeHost{}, ev, nil)
	l.d.Images = mapImages{} // 认不出仓库
	v := locate(t, l, true)
	if v.Origin.Verdict != "unknown" || !slices.Contains(v.Origin.Reasons, model.CodeLocNoCodeSource) || slices.Contains(v.Origin.Reasons, origin.ReasonLocationNotPrecise) {
		t.Errorf("没有代码来源：%v", v.Origin.Reasons)
	}
	empty := errorgroups.CodeEvidence{Namespace: "shop", Service: "checkout", Environment: "dev", FirstSeen: tHist, StackSample: -1, Samples: []apm.ErrorSample{}}
	v = locate(t, locateFixture(&fakeHost{order: []string{shaOld, shaLive}}, empty, nil), true)
	if !slices.Equal(v.Origin.Reasons, []string{model.CodeLocNoSamples}) {
		t.Errorf("没有样例：%v", v.Origin.Reasons)
	}
	// 阳性对照：按路由搜到候选（定位到了候选）→ 仍是「只有候选」
	host := &fakeHost{order: []string{shaOld, shaLive}, tree: []string{"internal/checkout/routes.go"}, search: []codehost.CodeSearchResult{{Path: "internal/checkout/routes.go"}}}
	cand := errorgroups.CodeEvidence{Namespace: "shop", Service: "checkout", Environment: "dev", FirstSeen: tHist, StackSample: -1,
		Samples: []apm.ErrorSample{{Pod: pod(), Route: "/orders/{id}"}}}
	v = locate(t, locateFixture(host, cand, twoReleases()), true)
	if !slices.Equal(v.Origin.Reasons, []string{origin.ReasonLocationNotPrecise}) {
		t.Errorf("只有候选：%v", v.Origin.Reasons)
	}
}
