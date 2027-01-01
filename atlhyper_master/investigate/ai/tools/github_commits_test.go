package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

// fakeCommitGitHub 列提交与读一个提交；owner/private-repo 是私有仓库（不在可读名单）
type fakeCommitGitHub struct {
	codehost.CodeHost
	commits []codehost.Commit
	reads   []string // GetCommit 读过的提交号
}

func (f *fakeCommitGitHub) IsPrivateRepo(_ context.Context, repo string) (bool, error) {
	return repo == "owner/private-repo", nil
}

func (f *fakeCommitGitHub) ListCommits(_ context.Context, _ string, q codehost.CommitQuery) ([]codehost.Commit, error) {
	limit := q.Limit
	if limit < len(f.commits) {
		return f.commits[:limit], nil
	}
	return f.commits, nil
}

func (f *fakeCommitGitHub) GetCommit(_ context.Context, _, sha string) (*codehost.CommitDetail, error) {
	f.reads = append(f.reads, sha)
	for _, c := range f.commits {
		if strings.HasPrefix(c.SHA, sha) || strings.HasPrefix(sha, c.SHA) {
			return &codehost.CommitDetail{Commit: c}, nil
		}
	}
	return nil, codehost.ErrNotFound
}

// releaseMessage 一次发布合并了很多 PR 的长说明：标题一行，正文约 runes 个字符
func releaseMessage(title string, runes int) string {
	var b strings.Builder
	b.WriteString(title + "\n\n")
	for i := 0; b.Len() < runes; i++ {
		b.WriteString("* 合并的改动说明，一行一个 PR，写得很长很长 (#100)\n")
	}
	return b.String()
}

func commitRegistry(gh *fakeCommitGitHub) *toolkit.Registry {
	reg := toolkit.NewRegistry()
	reg.Register(codeTools(gh, NewGitHubRepoScope(gh, nil), nil)...)
	return reg
}

func fiveReleases() []codehost.Commit {
	base := time.Date(2026, 12, 6, 17, 10, 19, 0, time.UTC)
	var out []codehost.Commit
	for i, sha := range []string{"e1353a9", "4f5c472", "30385d1", "645af72", "6973b6b"} {
		out = append(out, codehost.Commit{SHA: sha, Author: "dev-a", AvatarURL: "https://example.com/a.png", Date: base.Add(-time.Duration(i) * 24 * time.Hour),
			Message: releaseMessage("release: 第 "+sha+" 次发布 (#1–#20)", 38000)})
	}
	return out
}

// 列提交：每条说明长达几万字时，5 条的提交号、时间、作者、标题行都在，且排在前面；正文不给、给出全文多长
func TestRecentCommits_TitleOnlyWithDateFirst(t *testing.T) {
	gh := &fakeCommitGitHub{commits: fiveReleases()}
	out, err := execTool(context.Background(), commitRegistry(gh), "c1", allowAll, "github_recent_commits", `{"repo":"owner/repo","limit":5}`)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(out)); n > 3000 {
		t.Errorf("结果 %d 个字符，说明正文不该交出来", n)
	}
	if strings.Contains(out, "合并的改动说明") || strings.Contains(out, "avatarUrl") {
		t.Errorf("只给标题行、不给头像：%s", out)
	}
	var res struct {
		Count   int `json:"count"`
		Commits []struct {
			SHA              string    `json:"sha"`
			Date             time.Time `json:"date"`
			Author           string    `json:"author"`
			Title            string    `json:"title"`
			FullMessageChars int       `json:"fullMessageChars"`
		} `json:"commits"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	if res.Count != 5 || len(res.Commits) != 5 {
		t.Fatalf("count=%d 条数=%d，want 5", res.Count, len(res.Commits))
	}
	for i, c := range res.Commits {
		want := gh.commits[i]
		if c.SHA != want.SHA || !c.Date.Equal(want.Date) || c.Author != "dev-a" || c.Title != want.Title() {
			t.Errorf("第 %d 条 = %+v", i, c)
		}
		if c.FullMessageChars != len([]rune(want.Message)) {
			t.Errorf("第 %d 条全文 %d 个字符，want %d", i, c.FullMessageChars, len([]rune(want.Message)))
		}
	}
	// 每条里提交号、时间、作者在标题之前（结果被截断时先丢的是后面的）
	first := out[strings.Index(out, `{"sha"`):]
	if i, j, k, l := strings.Index(first, `"sha"`), strings.Index(first, `"date"`), strings.Index(first, `"author"`), strings.Index(first, `"title"`); !(i < j && j < k && k < l) {
		t.Errorf("字段顺序不对：%s", first[:200])
	}
	if !strings.Contains(out, "github_read_commit") {
		t.Error("说明不止一行时要指出怎么看全文")
	}
}

// 标题行本身太长：截短并标明
func TestRecentCommits_LongTitleClipped(t *testing.T) {
	long := strings.Repeat("长", codehost.MaxCommitTitleRunes+50)
	gh := &fakeCommitGitHub{commits: []codehost.Commit{{SHA: "abc1234", Author: "dev", Message: long}}}
	out, err := execTool(context.Background(), commitRegistry(gh), "c1", allowAll, "github_recent_commits", `{"repo":"owner/repo"}`)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Commits []struct {
			Title        string `json:"title"`
			TitleClipped bool   `json:"titleClipped"`
		} `json:"commits"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Commits) != 1 {
		t.Fatalf("%v：%s", err, out)
	}
	c := res.Commits[0]
	if !c.TitleClipped || len([]rune(c.Title)) > codehost.MaxCommitTitleRunes+10 || !strings.HasPrefix(c.Title, strings.Repeat("长", codehost.MaxCommitTitleRunes)) {
		t.Errorf("标题应截短并标明：clipped=%v 长 %d", c.TitleClipped, len([]rune(c.Title)))
	}
	// 阳性对照：短标题不标
	gh.commits[0].Message = "短标题"
	out, _ = execTool(context.Background(), commitRegistry(gh), "c1", allowAll, "github_recent_commits", `{"repo":"owner/repo"}`)
	if strings.Contains(out, "titleClipped") || strings.Contains(out, "fullMessageChars") {
		t.Errorf("一行就说完的说明不标截短、不给全文长度：%s", out)
	}
}

// 读一个提交的完整说明：分段给，提交号、时间、作者、全文长度与下一段从哪开始排在说明之前
func TestReadCommit_PagesFullMessage(t *testing.T) {
	gh := &fakeCommitGitHub{commits: fiveReleases()}
	reg := commitRegistry(gh)
	total := len([]rune(gh.commits[0].Message))
	type page struct {
		SHA        string    `json:"sha"`
		Date       time.Time `json:"date"`
		Author     string    `json:"author"`
		TotalChars int       `json:"totalChars"`
		From       int       `json:"from"`
		NextOffset int       `json:"nextOffset"`
		Message    string    `json:"message"`
	}
	read := func(params string) (page, string) {
		t.Helper()
		out, err := execTool(context.Background(), reg, "c1", allowAll, "github_read_commit", params)
		if err != nil {
			t.Fatalf("%s：%v", params, err)
		}
		var p page
		if err := json.Unmarshal([]byte(out), &p); err != nil {
			t.Fatalf("%v：%s", err, out)
		}
		return p, out
	}
	p, out := read(`{"repo":"owner/repo","sha":"e1353a9"}`)
	if p.SHA != "e1353a9" || p.Author != "dev-a" || p.Date.IsZero() || p.TotalChars != total || p.From != 0 || p.NextOffset != maxCommitMessageRunes {
		t.Errorf("第一段 = %+v（全文 %d）", p, total)
	}
	if got := len([]rune(p.Message)); got != maxCommitMessageRunes || !strings.HasPrefix(p.Message, "release: 第 e1353a9 次发布") {
		t.Errorf("第一段 %d 个字符", got)
	}
	if strings.Index(out, `"nextOffset"`) > strings.Index(out, `"message"`) || strings.Index(out, `"date"`) > strings.Index(out, `"message"`) {
		t.Errorf("头部字段要排在说明之前：%s", out[:200])
	}
	// 接着读到最后一段：没有下一段
	last := (total - 1) / maxCommitMessageRunes * maxCommitMessageRunes
	p, _ = read(`{"repo":"owner/repo","sha":"e1353a9","offset":` + strconv.Itoa(last) + `}`)
	if p.From != last || p.NextOffset != 0 || len([]rune(p.Message)) != total-last {
		t.Errorf("最后一段 = from %d next %d 长 %d，want from %d 长 %d", p.From, p.NextOffset, len([]rune(p.Message)), last, total-last)
	}
	// 超出全文：报错，⛔ 不给空说明
	if _, err := execTool(context.Background(), reg, "c1", allowAll, "github_read_commit", `{"repo":"owner/repo","sha":"e1353a9","offset":`+strconv.Itoa(total+1)+`}`); err == nil {
		t.Error("offset 超过全文长度应报错")
	}
}

// 读一个提交同样受仓库范围限定；提交号只认十六进制
func TestReadCommit_ScopeAndSHA(t *testing.T) {
	gh := &fakeCommitGitHub{commits: fiveReleases()}
	reg := commitRegistry(gh)
	if _, err := execTool(context.Background(), reg, "c1", allowAll, "github_read_commit", `{"repo":"owner/private-repo","sha":"e1353a9"}`); err == nil || len(gh.reads) != 0 {
		t.Errorf("不在可读范围的私有仓库不应读：err=%v reads=%v", err, gh.reads)
	}
	for _, bad := range []string{"main", "../x", "e135"} {
		if _, err := execTool(context.Background(), reg, "c1", allowAll, "github_read_commit", `{"repo":"owner/repo","sha":"`+bad+`"}`); !errors.Is(err, toolkit.ErrInvalidParams) {
			t.Errorf("提交号 %q 应按参数不合格拒绝：%v", bad, err)
		}
	}
	if len(gh.reads) != 0 {
		t.Errorf("参数不合格时不应读：%v", gh.reads)
	}
	// 阳性对照：公开仓库照常读到
	if _, err := execTool(context.Background(), reg, "c1", allowAll, "github_read_commit", `{"repo":"owner/repo","sha":"4f5c472"}`); err != nil || len(gh.reads) != 1 {
		t.Errorf("公开仓库应读到：err=%v reads=%v", err, gh.reads)
	}
}
