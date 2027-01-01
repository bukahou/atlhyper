package codelocate

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/code/codelocate/origin"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/modeltime"
)

// 码 → 给模型看的话（调查上下文「代码位置」一节与读代码的工具共用；页面的中日文在前端按同一套码取）
var (
	methodForModel = map[string]string{
		model.CodeMethodStack: "按调用栈", model.CodeMethodLogLocation: "按日志记的源码位置（日志写在这一行，不一定是出错的那一行）",
		model.CodeMethodSpanCode: "按出错那一段上记的源码位置", model.CodeMethodSearch: "按路由在默认分支上搜到的候选（把握低）",
	}
	precisionForModel = map[string]string{
		model.CodePrecisionLine: "到行", model.CodePrecisionFunction: "只到函数", model.CodePrecisionCandidates: "只有候选",
	}
	basisForModel  = map[string]string{"image": "镜像标注", "resource": "应用自报的 vcs 属性", "version": "版本号里的提交号", "registration": "人工登记"}
	sampleForModel = map[string]string{
		model.CodeSampleRevPod: "出错的 Pod 还在、它跑的提交", model.CodeSampleRevHistory: "出错的 Pod 已换掉，按那时在线的版本",
		model.CodeSampleRevVersion: "出错时几个版本同时在线，按样例的版本号认出", model.CodeSampleRevUnknown: "认不出出错的样例跑的是哪个提交，按现在线上的提交（行号可能对不上）",
	}
	reasonForModel = map[string]string{
		model.CodeLocNoStack: "样例里没有调用栈", model.CodeLocStackUnrecognized: "调用栈格式认不出", model.CodeLocNoOwnFrame: "调用栈里没有这个服务仓库里的帧",
		model.CodeLocNoLogLocation: "日志没带源码位置", model.CodeLocNoSpanCode: "出错那一段没带源码位置", model.CodeLocNoCodeSource: "不知道这个服务的仓库",
		model.CodeLocRepoNotReadable: "仓库读不了（不在可读范围或没连 GitHub）", model.CodeLocRevisionUnknown: "不知道出错的 Pod 跑的是哪个提交",
		model.CodeLocNotInRepo: "记下的文件在那个提交里找不到", model.CodeLocTreeTruncated: "仓库目录树太大没给全", model.CodeLocNoRoute: "出错那一段没有路由",
		model.CodeLocSearchNoMatch: "按路由搜不到", model.CodeLocSearchOnlyTests: "按路由搜到的都是测试文件", model.CodeLocSearchRateLimited: "代码搜索限流中",
		model.CodeLocGitHubRateLimited: "GitHub 限流中", model.CodeLocGitHubFailed: "调 GitHub 没成功", model.CodeLocCallBudgetExceeded: "调 GitHub 的次数用完了",
		model.CodeLocContentHidden: "没有读调用栈与样例的权限", model.CodeLocNoSamples: "这段时间里没有样例",
		model.CodeLocSampleRevisionUnknown: "认不出出错的样例跑的是哪个提交",
		model.CodeLocOnlyGenerated:         "对到的只有生成的代码（文件头标着不要手改），没当成出错的地方",
		model.CodeLocGeneratedUnchecked:    "有文件没读到文件头，没判是不是生成的代码",
		origin.ReasonErrorBeforeChange:     "这种错误在改这几行的提交上线之前就有了", origin.ReasonCodeUnchangedSinceBeforeHistory: "这几行在有记录的最早一次发布之前就是这样，错误是之后才出现的（旧问题新发现）",
		origin.ReasonLocationNotPrecise: "位置只有候选或只到函数，不做判断", origin.ReasonBlameFailed: "按行追溯没成功", origin.ReasonNoHistory: "没有这个工作负载的版本历史",
		origin.ReasonChangeNotLive: "有记录的发布都不包含这个改动", origin.ReasonHistoryTooShort: "这几行与这种错误都早于有记录的最早一次发布，看不出先后",
		origin.ReasonFirstSeenUnknown: "不知道这种错误第一次出现在什么时候", origin.ReasonErrorGroupTooOld: "这种错误比保留期还老",
	}
	verdictForModel = map[string]string{origin.VerdictIntroduced: "新引入", origin.VerdictPreexisting: "旧问题", origin.VerdictUnknown: "判断不了"}
)

// ReasonsForModel 一组原因码写成话（认不出的码照原样）
func ReasonsForModel(codes []string) string {
	parts := make([]string, 0, len(codes))
	for _, c := range codes {
		if s, ok := reasonForModel[c]; ok {
			parts = append(parts, s)
		} else {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, "；")
}

// DescribeForModel 一种错误的代码位置与新旧判断写成几行话（⛔ 不含代码内容）；时间按 loc 写（nil = UTC）
func DescribeForModel(v *model.ErrorCodeView, loc *time.Location) []string {
	if loc == nil {
		loc = time.UTC
	}
	at := func(s string) string {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return s
		}
		return modeltime.Stamp(t, loc)
	}
	var lines []string
	src := v.Source
	if slices.Contains(v.Reasons, model.CodeLocRepoNotReadable) {
		src.Repo = "" // 读不了的仓库不写名字（与代码来源工具同一条规则：私有仓库名本身也是内容）
	}
	if src.Repo != "" && src.Short != "" {
		l := fmt.Sprintf("仓库 %s @ %s（仓库靠%s认出，提交靠%s认出", src.Repo, src.Short, basisForModel[src.RepoBasis], basisForModel[src.RevisionBasis])
		if s := sampleForModel[src.SampleRevision]; s != "" {
			l += "；" + s
		}
		lines = append(lines, l+"）")
	} else if src.Repo != "" {
		lines = append(lines, "仓库 "+src.Repo+"（不知道出错时跑的是哪个提交）")
	}
	switch {
	case v.Primary != nil:
		l := fmt.Sprintf("定位：%s，%s；主位置 %s", methodForModel[v.Method], precisionForModel[v.Precision], v.Primary.RepoPath)
		if v.Primary.Line > 0 {
			l += fmt.Sprintf(":%d", v.Primary.Line)
		}
		if v.Primary.Function != "" {
			l += "（" + v.Primary.Function + "）"
		}
		lines = append(lines, l)
	case len(v.Candidates) > 0:
		paths := make([]string, 0, len(v.Candidates))
		for _, c := range v.Candidates {
			p := c.RepoPath
			if c.Line > 0 {
				p += fmt.Sprintf(":%d", c.Line)
			}
			paths = append(paths, p)
		}
		lines = append(lines, fmt.Sprintf("定位：%s，只有候选：%s", methodForModel[v.Method], strings.Join(paths, "、")))
	default:
		lines = append(lines, "定位不到出错的代码："+ReasonsForModel(v.Reasons))
	}
	if v.Primary != nil || len(v.Candidates) > 0 {
		if extra := withoutRoutine(v.Reasons); len(extra) > 0 {
			lines = append(lines, "定位时的说明："+ReasonsForModel(extra))
		}
	}
	lines = append(lines, describeOrigin(v.Origin, at)...)
	return lines
}

// withoutRoutine 定位到了时，退到下一步的那几个原因（没有调用栈、日志没带位置……）不再列，只留会影响把握的
func withoutRoutine(codes []string) []string {
	var out []string
	for _, c := range codes {
		switch c {
		case model.CodeLocNoStack, model.CodeLocNoLogLocation, model.CodeLocNoSpanCode, model.CodeLocNoRoute, model.CodeLocNoOwnFrame:
			continue
		}
		out = append(out, c)
	}
	return out
}

func describeOrigin(o model.CodeOrigin, at func(string) string) []string {
	l := "新引入还是旧问题（后端的判断）：" + verdictForModel[o.Verdict]
	if len(o.Reasons) > 0 {
		l += "（" + ReasonsForModel(o.Reasons) + "）"
	}
	lines := []string{l}
	var facts []string
	if c := o.LastChange; c != nil {
		facts = append(facts, fmt.Sprintf("这几行最后的改动是提交 %s（%s，%s）", c.Short, at(c.At), c.Title))
	}
	if s := o.LiveSince; s != nil {
		switch s.Basis {
		case origin.LiveHistory:
			facts = append(facts, fmt.Sprintf("随版本 %s 上线（%s 开始运行）", s.Revision, at(s.At)))
		case origin.LiveBeforeHistory:
			facts = append(facts, fmt.Sprintf("早于有记录的最早一次发布（%s）", at(s.HistoryFrom)))
		case origin.LiveNotInHistory:
			facts = append(facts, "有记录的发布都不包含它")
		}
	}
	if f := o.FirstSeen; f != nil {
		fs := "这种错误第一次出现在 " + at(f.At)
		if f.Basis == firstSeenRetentionFloor {
			fs += "（比保留期还老，真正的更早）"
		}
		facts = append(facts, fs)
	}
	if o.GapSeconds != nil {
		facts = append(facts, fmt.Sprintf("上线后 %s 第一次出现", (time.Duration(*o.GapSeconds)*time.Second).String()))
	}
	if len(facts) > 0 {
		lines = append(lines, "依据："+strings.Join(facts, "；"))
	}
	for _, r := range o.ReleasesBefore {
		l := fmt.Sprintf("第一次出现之前的发布：%s 开始运行 · %s → %s", at(r.At), r.FromRevision, r.ToRevision)
		if !r.Compared {
			l += " · 没比较成"
		} else {
			l += fmt.Sprintf(" · 带进 %d 个提交", r.Commits)
			if len(r.TouchedStackFiles) > 0 {
				l += "，改了栈上的 " + strings.Join(r.TouchedStackFiles, "、")
			} else {
				l += "，没改栈上的文件"
			}
		}
		lines = append(lines, l)
	}
	return lines
}
