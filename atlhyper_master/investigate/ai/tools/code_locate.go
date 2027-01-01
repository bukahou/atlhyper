package tools

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/codeframe"
	"AtlHyper/atlhyper_master/shared/model"
)

// 定位一种错误：默认看最近 24 小时的样例（最多与错误页同一个 7 天），自己代码的帧最多给几帧
const (
	locateDefaultSpan = 24 * time.Hour
	maxLocatedFrames  = 5
)

type codeLocateErrorParams struct {
	Fingerprint string `json:"fingerprint" jsonschema:"错误的指纹（16 位十六进制，从错误列表、事件详情或上下文里取）"`
	Since       string `json:"since,omitempty" jsonschema:"取最近多久的样例，如 1h、24h、7d（不填为 24h）"`
}

// locatedFrame 自己的代码的一帧
type locatedFrame struct {
	Index    int    `json:"index"`
	Function string `json:"function"`
	At       string `json:"at"` // 仓库路径:行
}

func codeLocateErrorTool(e codeEnv) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[codeLocateErrorParams]{
		Name: codeLocateErrorToolName,
		Description: fmt.Sprintf("后端把一种错误对到代码：用的仓库与提交（出错的样例跑的那个）、靠什么定位的、能到什么程度、主位置（仓库路径:行、函数）、"+
			"调用栈里自己的代码的几帧（最多 %d 帧）、新引入还是旧问题的判断与依据（改这几行的提交、随哪次发布上线、这种错误第一次出现）、"+
			"定位不到时为什么。不含代码内容。新引入还是旧问题以它为准，不要自己推断提交与发布的先后。", maxLocatedFrames),
		Mentions:    []toolkit.Mention{{Tools: []string{CodeReadFileToolName}, Text: "要看那几行的代码用 %s。"}},
		Permission:  toolkit.PermCodeRead,
		Sensitivity: toolkit.S1Content, // 仓库、路径、调用栈的帧
		Label:       toolkit.LabelCode,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["since"].Pattern = errorsSincePattern
		},
		Handler: codeTool(func(ctx context.Context, clusterID string, p codeLocateErrorParams) (string, error) {
			if e.locator == nil {
				return "", errNotWired("定位到代码")
			}
			if !model.ValidErrorFingerprint(p.Fingerprint) {
				return "", fmt.Errorf("%w：要给 16 位十六进制的指纹", toolkit.ErrInvalidParams)
			}
			from, to, err := absoluteOrSince(p.Since, "", "", locateDefaultSpan, errorsMaxWindow, time.Now())
			if err != nil {
				return "", err
			}
			content := toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermTracesRead, Sensitivity: toolkit.S1Content})
			v, err := e.locator.LocateError(ctx, codelocate.ErrorQuery{ClusterID: clusterID, Fingerprint: p.Fingerprint, From: from, To: to, CanReadContent: content})
			switch {
			case errors.Is(err, model.ErrErrorGroupNotFound):
				return "", fmt.Errorf("%w：没有指纹为 %s 的错误", toolkit.ErrNotFound, p.Fingerprint)
			case err != nil:
				return "", fmt.Errorf("定位失败: %w", err)
			}
			if !hiddenRepo(v) && v.Source.Revision != "" {
				seenCodeOf(ctx).Add(v.Source.Repo, v.Source.Revision)
			}
			return marshal(locatedForModel(v))
		}),
	})
}

// locatedForModel 给模型的结果：几行话（与调查上下文「代码位置」一节同一份）+ 结构化的几项
func locatedForModel(v *model.ErrorCodeView) map[string]any {
	framesOf := func(class string) []locatedFrame {
		frames := []locatedFrame{}
		for _, f := range v.Frames {
			if f.Class != class || f.RepoPath == "" || len(frames) == maxLocatedFrames {
				continue
			}
			at := f.RepoPath
			if f.Line > 0 {
				at += fmt.Sprintf(":%d", f.Line)
			}
			frames = append(frames, locatedFrame{Index: f.Index, Function: f.Function, At: at})
		}
		return frames
	}
	out := map[string]any{
		"summary": codelocate.DescribeForModel(v, nil),
		"method":  v.Method, "precision": v.Precision, "ownFrames": framesOf(string(codeframe.Own)),
		"verdict": v.Origin.Verdict, "verdictReasons": v.Origin.Reasons,
	}
	// 在仓库里、但文件是生成的帧另列：改它要改生成它的定义，不是改这个文件
	if g := framesOf(model.ErrorFrameGenerated); len(g) > 0 {
		out["generatedFrames"] = g
	}
	if !hiddenRepo(v) {
		out["repo"], out["revision"] = v.Source.Repo, v.Source.Short
	}
	if v.Primary != nil {
		out["primary"] = map[string]any{"path": v.Primary.RepoPath, "line": v.Primary.Line, "function": v.Primary.Function}
	}
	return out
}

func hiddenRepo(v *model.ErrorCodeView) bool {
	for _, r := range v.Reasons {
		if r == model.CodeLocRepoNotReadable {
			return true
		}
	}
	return v.Source.Repo == ""
}
