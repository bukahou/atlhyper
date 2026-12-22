package codelocate

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/codehost"
	"AtlHyper/atlhyper_master_v2/codelocate/redact"
	"AtlHyper/common/truncate"
)

// AI 读代码的上限（工具说明从这里渲染）
const (
	ReadMaxLines   = 400              // 读文件一次最多几行
	ReadMaxRunes   = 10000            // 读文件一次最多几个字符
	BlameMaxLines  = 80               // 按行追溯一次最多几行
	RecentPathMax  = 20               // 一个路径最近几个提交
	readLineRunes  = snippetLineRunes // 每行最多几个字符（与片段相同）
	DefaultHeadRef = "HEAD"
)

// FileLines 读到的一段（凭据类文件不给内容；Secret 清单的值与疑似凭据已替换）
type FileLines struct {
	Repo, Revision, Path string
	TotalLines           int
	From, To             int // 给的行段（1 起，含两端）；没给内容时为 0
	Lines                []string
	// Clipped 按字符上限截了：To 是截到的那一行
	Clipped  bool
	Redacted bool
	// Withheld 没给内容的原因（credential_file）；给了为空串
	Withheld string
}

// BlameSegment 按行追溯的一段：这几行最后由哪个提交改的
type BlameSegment struct {
	From, To int
	SHA      string
	At       time.Time
	Title    string
	Author   string
}

// sourceLines 文件内容交出去之前：Secret 清单的值与疑似凭据替换掉，再按行切（片段与 AI 读文件共用）
func sourceLines(content string) (lines []string, redacted bool) {
	cleaned := redact.SecretManifests(content)
	scrubbed, counts := scrub.Text(cleaned)
	all := strings.Split(strings.ReplaceAll(scrubbed, "\r\n", "\n"), "\n")
	if len(all) > 0 && all[len(all)-1] == "" {
		all = all[:len(all)-1]
	}
	return all, cleaned != content || scrub.Total(counts) > 0
}

// ResolvedCode 按服务问代码时读哪个仓库、哪个提交
type ResolvedCode struct {
	Repo, SHA string // SHA 是完整提交号
	Private   bool
	Service   ServiceID // 用的是哪个服务、哪个环境（给的是 K8s Service 名或没给环境时，与问的可能不同）
}

// Resolve 按服务问代码：这个服务的代码来源的仓库与要读的提交（线上的那个，或给定的、它线上或版本历史里出现过的提交；
// 与片段接口同一条规则，⛔ 不收任意仓库与提交）
func (l *Locator) Resolve(ctx context.Context, t CodeTarget) (ResolvedCode, error) {
	sc, sha, err := l.open(ctx, t)
	if err != nil {
		return ResolvedCode{}, err
	}
	return ResolvedCode{Repo: sc.repo, SHA: sha, Private: sc.private, Service: sc.id}, nil
}

// ReadRepoLines 一个仓库一个提交（完整提交号）里一个文件的第 from–to 行（不给 to 时读到 from+ReadMaxLines-1）；
// 按仓库问时调用方先过仓库范围，按服务问时先 Resolve。凭据类文件不读、不给内容
func ReadRepoLines(ctx context.Context, host codehost.CodeHost, repo, sha, path string, from, to int) (*FileLines, error) {
	clean, err := codehost.CleanPath(path, false)
	if err != nil {
		return nil, ErrInvalidPath
	}
	out := &FileLines{Repo: repo, Revision: sha, Path: clean, Lines: []string{}}
	if redact.IsCredentialFile(clean) {
		out.Withheld = withheldCredential
		return out, nil
	}
	f, err := host.ReadFile(ctx, repo, clean, sha)
	if err != nil {
		return nil, hostErr(err)
	}
	all, redacted := sourceLines(f.Content)
	out.TotalLines, out.Redacted = len(all), redacted
	from = max(1, from)
	if to <= 0 {
		to = from + ReadMaxLines - 1
	}
	to = min(to, from+ReadMaxLines-1, len(all))
	if from > len(all) || from > to {
		return nil, ErrCodeNotFound
	}
	runes := 0
	for i := from; i <= to; i++ {
		text := all[i-1]
		if utf8.RuneCountInString(text) > readLineRunes {
			text = truncate.Runes(text, readLineRunes, "…")
		}
		if runes+utf8.RuneCountInString(text)+1 > ReadMaxRunes && len(out.Lines) > 0 {
			out.Clipped = true
			break
		}
		runes += utf8.RuneCountInString(text) + 1
		out.Lines = append(out.Lines, text)
	}
	out.From, out.To = from, from+len(out.Lines)-1
	return out, nil
}

// RepoBlame 一个仓库一个提交（完整提交号）里一个文件第 from–to 行的按行追溯（行段最多 BlameMaxLines 行；调用方先过仓库范围）
func RepoBlame(ctx context.Context, host codehost.CodeHost, repo, sha, path string, from, to int) ([]BlameSegment, error) {
	from = max(1, from)
	if to <= 0 || to < from {
		to = from
	}
	to = min(to, from+BlameMaxLines-1)
	rs, err := host.Blame(ctx, repo, sha, path)
	if err != nil {
		return nil, hostErr(err)
	}
	out := []BlameSegment{}
	for _, r := range rs {
		if r.EndLine < from || r.StartLine > to {
			continue
		}
		title, _ := r.Commit.ShortTitle()
		out = append(out, BlameSegment{From: max(r.StartLine, from), To: min(r.EndLine, to), SHA: r.Commit.SHA, At: r.Commit.Date, Title: title, Author: r.Commit.Author})
	}
	return out, nil
}
