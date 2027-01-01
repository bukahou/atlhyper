package codelocate

import (
	"context"
	"errors"
	"strings"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate/frames"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// maxSearchCandidates 按路由搜到的最多列几个
const maxSearchCandidates = 5

// fallbacks 没有调用栈（或栈里没有自己的代码）时的退路：2 日志记的源码位置 → 3 段上的 code.* → 4 按路由搜代码；都不行时 method 留 none
func (lc *locating) fallbacks(ctx context.Context, ev *errorgroups.CodeEvidence) {
	if lc.byLogLocation(ctx, ev.Samples) || lc.bySpanCode(ctx, ev.Samples) {
		return
	}
	lc.bySearch(ctx, ev.Samples)
}

// place 一个记下的源码位置对到仓库：精确时成为主位置（frameIndex -1）；对到的是生成的文件时不算，往下一步走
func (lc *locating) place(ctx context.Context, method, file string, line int, function string) bool {
	if lc.idx == nil {
		return false
	}
	m := lc.mapFrame(ctx, frames.Frame{Function: function, File: file, Line: line})
	switch m.Match {
	case frames.MatchExact:
		if lc.isGenerated(ctx, m.RepoPath) {
			lc.reason(model.CodeLocOnlyGenerated)
			return false
		}
		lc.out.Method = method
		lc.out.Precision = model.CodePrecisionLine
		if line <= 0 {
			lc.out.Precision = model.CodePrecisionFunction
		}
		url := BlobURL(lc.sc.repo, lc.sha, m.RepoPath, line, 0)
		lc.out.Primary = &model.ErrorCodePrimary{FrameIndex: -1, RepoPath: m.RepoPath, Line: line, Function: function, URL: url}
		if line > 0 {
			lc.located = append(lc.located, locatedFrame{frameIndex: -1, repoPath: m.RepoPath, line: line})
		}
		return true
	case frames.MatchAmbiguous:
		lc.out.Method, lc.out.Precision = method, model.CodePrecisionCandidates
		for _, p := range m.Candidates {
			lc.out.Candidates = append(lc.out.Candidates, model.CodeCandidate{RepoPath: p, Line: line, Via: method, URL: BlobURL(lc.sc.repo, lc.sha, p, line, 0)})
		}
		return true
	}
	lc.reason(model.CodeLocNotInRepo)
	return false
}

// byLogLocation 第 2 步：同一段日志记录上的 code.file.path + code.line.number（「日志写在这一行，不一定是出错的那一行」）
func (lc *locating) byLogLocation(ctx context.Context, samples []apm.ErrorSample) bool {
	for _, sm := range samples {
		if sm.CodeFile != "" {
			return lc.place(ctx, model.CodeMethodLogLocation, sm.CodeFile, sm.CodeLine, sm.CodeFunction)
		}
	}
	lc.reason(model.CodeLocNoLogLocation)
	return false
}

// bySpanCode 第 3 步：出错那一段上的 code.*；只有函数名时按 JVM 的「类全名.方法」对文件（其余语言只到函数说不清文件）
func (lc *locating) bySpanCode(ctx context.Context, samples []apm.ErrorSample) bool {
	for _, sm := range samples {
		switch {
		case sm.SpanCodeFile != "":
			return lc.place(ctx, model.CodeMethodSpanCode, sm.SpanCodeFile, sm.SpanCodeLine, sm.SpanCodeFunction)
		case sm.SpanCodeFunction != "":
			if file := jvmFileOf(sm.SpanCodeFunction); file != "" {
				ok := lc.place(ctx, model.CodeMethodSpanCode, file, sm.SpanCodeLine, sm.SpanCodeFunction)
				if ok && lc.out.Primary != nil && sm.SpanCodeLine <= 0 {
					lc.out.Precision = model.CodePrecisionFunction
				}
				return ok
			}
		}
	}
	lc.reason(model.CodeLocNoSpanCode)
	return false
}

// jvmFileOf 「包.类.方法」→ 「类.java」（只认 JVM 形状：至少三段、类名首字母大写）；认不出为空串
func jvmFileOf(function string) string {
	parts := strings.Split(function, ".")
	if len(parts) < 3 {
		return ""
	}
	cls, _, _ := strings.Cut(parts[len(parts)-2], "$")
	if cls == "" || cls[0] < 'A' || cls[0] > 'Z' {
		return ""
	}
	return cls + ".java"
}

// bySearch 第 4 步：出错那一段的 http.route 在代码里搜（只搜默认分支），搜到的再到线上那个提交的目录树里核对，去掉测试文件与生成的文件
// （文件头的公认标记，与主位置同一个判断、合计同一个读取上限；没读到文件头的照旧列着，原因里写明没判）；候选、把握低
func (lc *locating) bySearch(ctx context.Context, samples []apm.ErrorSample) {
	if lc.idx == nil {
		return
	}
	route := ""
	for _, sm := range samples {
		if sm.Route != "" {
			route = sm.Route
			break
		}
	}
	if route == "" {
		lc.reason(model.CodeLocNoRoute)
		return
	}
	hits, err := lc.l.d.Code.SearchCode(ctx, lc.sc.repo, quoteSearchTerm(route))
	if err != nil {
		if errors.Is(err, codehost.ErrInvalid) {
			lc.reason(model.CodeLocSearchNoMatch)
		} else {
			lc.reason(reasonOf(err))
		}
		return
	}
	tests, generated := 0, 0
	for _, h := range hits {
		if !lc.idx.Has(h.Path) {
			continue // 默认分支上有、线上那个提交里没有
		}
		if frames.IsTestFile(h.Path) {
			tests++ // 测试里写着同一个路由，不是出错的地方
			continue
		}
		if lc.isGenerated(ctx, h.Path) {
			generated++ // 路由在生成的路由表里也写着，改不到那里
			continue
		}
		lc.out.Candidates = append(lc.out.Candidates, model.CodeCandidate{RepoPath: h.Path, Via: model.CodeMethodSearch, URL: BlobURL(lc.sc.repo, lc.sha, h.Path, 0, 0)})
		if len(lc.out.Candidates) == maxSearchCandidates {
			break
		}
	}
	switch {
	case len(lc.out.Candidates) == 0 && generated > 0:
		lc.reason(model.CodeLocOnlyGenerated)
		return
	case len(lc.out.Candidates) == 0 && tests > 0:
		lc.reason(model.CodeLocSearchOnlyTests)
		return
	case len(lc.out.Candidates) == 0:
		lc.reason(model.CodeLocSearchNoMatch)
		return
	}
	lc.out.Method, lc.out.Precision = model.CodeMethodSearch, model.CodePrecisionCandidates
}

// quoteSearchTerm 代码搜索按整段字面量搜：去掉引号与控制字符后加双引号（搜索词是结构化参数，不拼进别的限定）
func quoteSearchTerm(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '"' || r == '\\' || r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return `"` + b.String() + `"`
}
