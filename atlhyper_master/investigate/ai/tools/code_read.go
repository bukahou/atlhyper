package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/scrub"
)

// maxFoundPaths 按后缀或目录找路径最多给几条
const maxFoundPaths = 200

// 不知道仓库或线上提交时先查代码来源（清单上有 code_source 才点名）
var codeSourceHint = toolkit.Mention{Tools: []string{codeSourceToolName}, Text: "不知道服务的仓库或线上跑的是哪个提交时先用 %s 查。"}

type codeReadFileParams struct {
	codeWhere
	Path      string `json:"path" jsonschema:"文件路径，相对于仓库根目录"`
	StartLine int    `json:"startLine,omitempty" jsonschema:"从第几行起（1 起；不给从第 1 行）"`
	EndLine   int    `json:"endLine,omitempty" jsonschema:"到第几行（含）；不给时读到能给的最多行"`
}

type codeFindPathsParams struct {
	codeWhere
	Suffix string `json:"suffix,omitempty" jsonschema:"路径的结尾，如 checkout/api.go、CrashController.java（按整段路径名匹配）；与 dir 只给一种"`
	Dir    string `json:"dir,omitempty" jsonschema:"目录，如 internal/checkout（列出它下面的全部文件）；与 suffix 只给一种"`
}

// codeHeader 读到的是哪份代码（结果的第一行；调查步骤只存这一行）
func codeHeader(at codeAt, p string, from, to, total int) string {
	h := fmt.Sprintf("仓库 %s @ %s（%s）· %s", at.Repo, codehost.ShortSHA(at.SHA), codeAtText(at), p)
	if to > 0 {
		h += fmt.Sprintf(" · 第 %d–%d 行（共 %d 行）", from, to, total)
	}
	return h
}

func codeAtText(at codeAt) string {
	switch at.From {
	case codeAtLive:
		if env := at.environment(); env != "" {
			return "服务线上跑的提交，环境 " + env
		}
		return "服务线上跑的提交"
	case codeAtDefaultBranch:
		return "仓库默认分支"
	}
	return "给的提交"
}

func codeReadFileTool(e codeEnv) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[codeReadFileParams]{
		Name: CodeReadFileToolName,
		Description: fmt.Sprintf("读代码文件的一段：按服务读（namespace + service）时读这个服务线上跑的那个提交，按仓库读（repo）时读默认分支；"+
			"给 revision 时读那个提交。结果第一行写明仓库、提交、路径、给的行段与总行数，后面每行带行号。一次最多 %d 行、%d 个字符，"+
			"Kubernetes Secret 清单里的值与疑似凭据替换成 %s…>。看出错的那几行与调用它的地方时用。",
			codelocate.ReadMaxLines, codelocate.ReadMaxRunes, scrub.PlaceholderPrefix),
		Mentions:   []toolkit.Mention{codeSourceHint},
		Permission: toolkit.PermCodeRead, // 能读哪些仓库另由仓库范围、按服务读时另由这个服务的代码来源限定
		// 公认的凭据类文件（按文件名）整份是凭据档：各通道的上限都拦下它；其余是代码（内容档）
		Cases: []toolkit.AccessCase{
			{Match: credentialFileParam("path"), Access: toolkit.Access{Permission: toolkit.PermCodeRead, Sensitivity: toolkit.S2Credential},
				Label: toolkit.LabelCredentialFile, Instead: insteadOfCredentialFile()},
			{Access: toolkit.Access{Permission: toolkit.PermCodeRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelCode},
		},
		Refine: func(s *jsonschema.Schema) {
			codeWhereProps(s)
			s.Properties["startLine"].Minimum = ptr(1.0)
			s.Properties["endLine"].Minimum = ptr(1.0)
		},
		Handler: codeTool(func(ctx context.Context, clusterID string, p codeReadFileParams) (string, error) {
			if p.EndLine > 0 && p.StartLine > p.EndLine {
				return "", fmt.Errorf("%w：startLine 不能大于 endLine", toolkit.ErrInvalidParams)
			}
			at, err := e.where(ctx, clusterID, p.codeWhere)
			if err != nil {
				return "", err
			}
			fl, err := codelocate.ReadRepoLines(ctx, e.host, at.Repo, at.SHA, p.Path, p.StartLine, p.EndLine)
			if err != nil {
				return "", codeReadError(err)
			}
			if fl.Withheld != "" {
				return codeHeader(at, fl.Path, 0, 0, 0) + "\n凭据类文件，不给内容。" + insteadOfCredentialFile(), nil
			}
			header := codeHeader(at, fl.Path, fl.From, fl.To, fl.TotalLines)
			var b strings.Builder
			b.WriteString(header)
			for i, line := range fl.Lines {
				fmt.Fprintf(&b, "\n%d\t%s", fl.From+i, line)
			}
			if fl.Clipped {
				fmt.Fprintf(&b, "\n…（超过 %d 个字符，只给到第 %d 行；接着读从 startLine=%d 起）", codelocate.ReadMaxRunes, fl.To, fl.To+1)
			} else if fl.To < fl.TotalLines {
				fmt.Fprintf(&b, "\n…（后面还有到第 %d 行）", fl.TotalLines)
			}
			if fl.Redacted {
				b.WriteString("\n（其中 Secret 清单的值或疑似凭据已替换）")
			}
			return toolkit.WithRecord(b.String(), header)
		}),
	})
}

func codeFindPathsTool(e codeEnv) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[codeFindPathsParams]{
		Name: codeFindPathsToolName,
		Description: fmt.Sprintf("在代码的目录树里找路径：按服务读时是这个服务线上跑的那个提交，按仓库读时是默认分支；"+
			"suffix 按路径结尾找（只认整段路径名），dir 列出一个目录下的文件。最多 %d 条。调用栈里只有文件名或包路径、要找它在仓库里的位置时用。",
			maxFoundPaths),
		Mentions:    []toolkit.Mention{codeSourceHint},
		Permission:  toolkit.PermCodeRead,
		Sensitivity: toolkit.S1Content, // 私有仓库的目录结构
		Label:       toolkit.LabelCode,
		Refine:      codeWhereProps,
		Handler: codeTool(func(ctx context.Context, clusterID string, p codeFindPathsParams) (string, error) {
			suffix, dir := strings.Trim(p.Suffix, "/"), strings.Trim(p.Dir, "/")
			if (suffix == "") == (dir == "") {
				return "", fmt.Errorf("%w：suffix 与 dir 只给一种", toolkit.ErrInvalidParams)
			}
			at, err := e.where(ctx, clusterID, p.codeWhere)
			if err != nil {
				return "", err
			}
			tree, err := e.host.Tree(ctx, at.Repo, at.SHA)
			if err != nil {
				return "", codeReadError(err)
			}
			found := []string{}
			for _, f := range tree.Paths {
				if matchPath(f, suffix, dir) {
					if len(found) == maxFoundPaths {
						break
					}
					found = append(found, f)
				}
			}
			out := map[string]any{"repo": at.Repo, "revision": codehost.ShortSHA(at.SHA), "from": at.From, "paths": found, "count": len(found)}
			at.noteEnvironment(out)
			if len(found) == maxFoundPaths {
				out["note"] = fmt.Sprintf("只给了前 %d 条，换更长的 suffix 或更深的 dir 缩小范围", maxFoundPaths)
			}
			if tree.Truncated {
				out["treeTruncated"] = true // 仓库太大，GitHub 没给全：没找到不等于没有
			}
			return marshal(out)
		}),
	})
}

// matchPath 路径按整段结尾或目录匹配（suffix「api.go」不匹配「xapi.go」）
func matchPath(p, suffix, dir string) bool {
	if dir != "" {
		return strings.HasPrefix(p, dir+"/")
	}
	return p == suffix || strings.HasSuffix(p, "/"+suffix)
}
