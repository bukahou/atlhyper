package origin

import "AtlHyper/atlhyper_master/code/codehost"

// 「新引入」看哪几行（D5）：自己代码的前 StackFrames 帧，各取出错那一行前后 LinesAround 行，取其中最新的改动
const (
	StackFrames = 3
	LinesAround = 3
)

// Located 对到仓库里的一帧（自己的代码、精确到行）
type Located struct {
	FrameIndex int
	RepoPath   string
	Line       int
}

// LineWindow 一帧看的行范围 [From, To]
type LineWindow struct {
	FrameIndex int
	Path       string
	Line       int
	From, To   int
}

// Windows 前 StackFrames 帧（调用方按从出错那一帧往外的顺序给），各取前后 LinesAround 行
func Windows(frames []Located) []LineWindow {
	out := make([]LineWindow, 0, StackFrames)
	for _, f := range frames {
		if f.Line <= 0 || f.RepoPath == "" {
			continue
		}
		out = append(out, LineWindow{FrameIndex: f.FrameIndex, Path: f.RepoPath, Line: f.Line, From: max(1, f.Line-LinesAround), To: f.Line + LinesAround})
		if len(out) == StackFrames {
			break
		}
	}
	return out
}

// Change 改这几行的提交（各窗口里最新的那个）与它在哪一帧的哪几行
type Change struct {
	Commit codehost.Commit
	Window LineWindow
}

// LatestChange 各窗口里覆盖到的追溯段中提交时间最新的；blames 按路径给（某个路径没有就跳过它的窗口）。都没有时 ok = false
func LatestChange(ws []LineWindow, blames map[string][]codehost.BlameRange) (Change, bool) {
	var best Change
	found := false
	for _, w := range ws {
		for _, r := range blames[w.Path] {
			if r.EndLine < w.From || r.StartLine > w.To {
				continue
			}
			if !found || r.Commit.Date.After(best.Commit.Date) {
				best, found = Change{Commit: r.Commit, Window: w}, true
			}
		}
	}
	return best, found
}
