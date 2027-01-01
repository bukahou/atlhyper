package errorgroups

import (
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master/shared/codeframe"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// codeLocationOf 没有调用栈时给的源码位置：样例里第一个带源码位置的（同一段日志记录上的）；都没有为 nil
func codeLocationOf(samples []apm.ErrorSample) *model.ErrorCodeLocation {
	for _, sm := range samples {
		if sm.CodeFile != "" {
			return &model.ErrorCodeLocation{File: sm.CodeFile, Line: sm.CodeLine}
		}
	}
	return nil
}

// maxStackFrames 堆栈最多给几帧
const maxStackFrames = 60

// parseStack exception.stacktrace → 帧（从出错的那一帧往外）。认得四种语言运行时的标准写法：
//
//	Go     函数一行（main.f(0x1)），下一行 TAB 开头是 文件:行 +偏移
//	JVM    TAB + "at 包.类.方法(文件:行)"
//	Python "  File \"路径\", line 行, in 函数"（最外层在前，要倒过来）
//	Node   "    at 函数 (路径:行:列)" 或 "    at 路径:行:列"
//
// 这是运行时固定格式的结构化文本（不是给人读的说明），按格式取字段；都认不出时返回 nil，页面不画位置
func parseStack(text string) *model.ErrorStack {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var frames []model.ErrorStackFrame
	switch {
	case hasPrefixLine(lines, "\tat "):
		frames = parseJVM(lines)
	case strings.Contains(text, "Traceback (most recent call last):") || hasPrefixLine(lines, "  File \""):
		frames = parsePython(lines)
	case hasPrefixLine(lines, "    at "):
		frames = parseNode(lines)
	default:
		frames = parseGo(lines)
	}
	if len(frames) == 0 {
		return nil
	}
	out := &model.ErrorStack{Frames: frames}
	if len(out.Frames) > maxStackFrames {
		out.Frames, out.Truncated = out.Frames[:maxStackFrames], true
	}
	classes := make([]codeframe.Class, len(out.Frames))
	for i := range out.Frames {
		f := &out.Frames[i]
		classes[i] = codeframe.ClassOf(f.Function, f.File)
		f.Class = string(classes[i])
		if classes[i] == codeframe.Lib {
			out.LibFrames++
		}
	}
	out.CallPath = codeframe.SplitCallPath(classes, -1)
	return out
}

func hasPrefixLine(lines []string, prefix string) bool {
	for _, l := range lines {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

// parseGo 函数行 + 下一行「\t文件:行 +0x..」
func parseGo(lines []string) []model.ErrorStackFrame {
	var out []model.ErrorStackFrame
	for i := 0; i+1 < len(lines); i++ {
		fn, loc := lines[i], lines[i+1]
		if fn == "" || strings.HasPrefix(fn, "\t") || !strings.HasPrefix(loc, "\t") {
			continue
		}
		loc = strings.TrimPrefix(loc, "\t")
		if j := strings.LastIndex(loc, " +0x"); j >= 0 {
			loc = loc[:j]
		}
		file, line, ok := splitFileLine(loc)
		if !ok {
			continue
		}
		out = append(out, model.ErrorStackFrame{Function: goFunctionName(fn), File: file, Line: line})
		i++
	}
	return out
}

// goFunctionName 去掉参数表：main.(*T).f(0x1, ...) → main.(*T).f；「created by x.y in goroutine 7」→ x.y
func goFunctionName(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "created by ")
	if j := strings.Index(s, " in goroutine "); j >= 0 {
		s = s[:j]
	}
	if strings.HasSuffix(s, ")") {
		// 参数表从最后一个不在 (*T) 里的「(」开始
		depth := 0
		for j := len(s) - 1; j >= 0; j-- {
			switch s[j] {
			case ')':
				depth++
			case '(':
				depth--
				if depth == 0 {
					return s[:j]
				}
			}
		}
	}
	return s
}

// splitFileLine 「路径:行」或「路径:行:列」（路径里也可能有冒号：Windows 盘符、node:internal）
func splitFileLine(s string) (string, int, bool) {
	parts := strings.Split(s, ":")
	k := len(parts) - 1
	if k < 1 {
		return "", 0, false
	}
	n, err := strconv.Atoi(parts[k])
	if err != nil {
		return "", 0, false
	}
	// 最后两段都是数：行与列，取前一段
	if k >= 2 {
		if line, err := strconv.Atoi(parts[k-1]); err == nil {
			return strings.Join(parts[:k-1], ":"), line, true
		}
	}
	return strings.Join(parts[:k], ":"), n, true
}

// parseJVM 「at 包.类.方法(文件:行)」
func parseJVM(lines []string) []model.ErrorStackFrame {
	var out []model.ErrorStackFrame
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "at ") {
			continue
		}
		l = strings.TrimPrefix(l, "at ")
		open, close := strings.LastIndex(l, "("), strings.LastIndex(l, ")")
		f := model.ErrorStackFrame{Function: l}
		if open > 0 && close > open {
			f.Function = l[:open]
			if file, line, ok := splitFileLine(l[open+1 : close]); ok {
				f.File, f.Line = file, line
			} else {
				f.File = l[open+1 : close] // Native Method / Unknown Source
			}
		}
		// 模块前缀（java.base/java.lang.Thread.run）去掉，只留类全名
		if j := strings.Index(f.Function, "/"); j >= 0 {
			f.Function = f.Function[j+1:]
		}
		out = append(out, f)
	}
	return out
}

// parsePython 「File "路径", line 行, in 函数」，最外层在前 → 倒过来
func parsePython(lines []string) []model.ErrorStackFrame {
	var out []model.ErrorStackFrame
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "File \"") {
			continue
		}
		rest := strings.TrimPrefix(l, "File \"")
		q := strings.Index(rest, "\"")
		if q < 0 {
			continue
		}
		f := model.ErrorStackFrame{File: rest[:q]}
		for _, part := range strings.Split(rest[q+1:], ",") {
			part = strings.TrimSpace(part)
			if v, ok := strings.CutPrefix(part, "line "); ok {
				f.Line, _ = strconv.Atoi(v)
			} else if v, ok := strings.CutPrefix(part, "in "); ok {
				f.Function = v
			}
		}
		out = append(out, f)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// parseNode 「at 函数 (路径:行:列)」或「at 路径:行:列」
func parseNode(lines []string) []model.ErrorStackFrame {
	var out []model.ErrorStackFrame
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "at ") {
			continue
		}
		l = strings.TrimPrefix(l, "at ")
		f := model.ErrorStackFrame{}
		loc := l
		if open := strings.LastIndex(l, " ("); open >= 0 && strings.HasSuffix(l, ")") {
			f.Function, loc = l[:open], l[open+2:len(l)-1]
		}
		if file, line, ok := splitFileLine(loc); ok {
			f.File, f.Line = file, line
		} else {
			f.File = loc
		}
		if f.Function == "" {
			f.Function = "(anonymous)"
		}
		out = append(out, f)
	}
	return out
}
