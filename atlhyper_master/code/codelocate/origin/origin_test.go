package origin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
)

func sha(c byte) string { return strings.Repeat(string(c), 40) }

var t0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// linearRepo 一条直线的历史：order 里靠后的包含靠前的；记下比较了几次
type linearRepo struct {
	order []string
	mu    sync.Mutex // 几次比较一起来
	calls int
	fail  error
	files map[string][]string // 「base...head」→ 改了的文件
}

func (r *linearRepo) pos(s string) int {
	for i, x := range r.order {
		if strings.HasPrefix(x, s) || strings.HasPrefix(s, x) {
			return i
		}
	}
	return -1
}

func (r *linearRepo) CompareCommits(_ context.Context, _, base, head string) (*codehost.Comparison, error) {
	r.mu.Lock()
	r.calls++
	r.mu.Unlock()
	if r.fail != nil {
		return nil, r.fail
	}
	b, h := r.pos(base), r.pos(head)
	if b < 0 || h < 0 {
		return nil, codehost.ErrNotFound
	}
	out := &codehost.Comparison{}
	switch {
	case b == h:
		out.Status = codehost.CompareIdentical
	case b < h:
		out.Status, out.AheadBy = codehost.CompareAhead, h-b
		for i := b + 1; i <= h; i++ {
			out.Commits = append(out.Commits, codehost.Commit{SHA: r.order[i]})
		}
	default:
		out.Status = codehost.CompareBehind
	}
	for _, f := range r.files[base+"..."+head] {
		out.Files = append(out.Files, codehost.CommitFile{Path: f})
	}
	return out, nil
}

// D5：自己代码的前 3 帧，各取出错那一行前后 3 行；取最新的改动（按提交时间），写清是哪一帧哪几行
func TestWindowsAndLatestChange(t *testing.T) {
	ws := Windows([]Located{{FrameIndex: 0, RepoPath: "internal/a.go", Line: 2}, {FrameIndex: 2, RepoPath: "internal/b.go", Line: 40},
		{FrameIndex: 3, RepoPath: "internal/a.go", Line: 90}, {FrameIndex: 5, RepoPath: "internal/c.go", Line: 7}})
	want := []LineWindow{{FrameIndex: 0, Path: "internal/a.go", Line: 2, From: 1, To: 5}, {FrameIndex: 2, Path: "internal/b.go", Line: 40, From: 37, To: 43},
		{FrameIndex: 3, Path: "internal/a.go", Line: 90, From: 87, To: 93}}
	if !slices.Equal(ws, want) {
		t.Fatalf("窗口：%+v", ws)
	}
	old := codehost.Commit{SHA: sha('1'), Date: t0}
	newer := codehost.Commit{SHA: sha('2'), Date: t0.Add(48 * time.Hour)}
	outside := codehost.Commit{SHA: sha('3'), Date: t0.Add(96 * time.Hour)}
	blames := map[string][]codehost.BlameRange{
		"internal/a.go": {{StartLine: 1, EndLine: 80, Commit: old}, {StartLine: 81, EndLine: 86, Commit: outside}, {StartLine: 87, EndLine: 100, Commit: old}},
		"internal/b.go": {{StartLine: 1, EndLine: 38, Commit: old}, {StartLine: 39, EndLine: 39, Commit: newer}, {StartLine: 40, EndLine: 60, Commit: old}},
	}
	c, ok := LatestChange(ws, blames)
	if !ok || c.Commit.SHA != newer.SHA || c.Window.FrameIndex != 2 {
		t.Errorf("最新的改动：%+v", c)
	}
	// 只看主位置那一帧时（对照）：是旧的那个
	if c, ok := LatestChange(ws[:1], blames); !ok || c.Commit.SHA != old.SHA {
		t.Errorf("对照：%+v", c)
	}
	if _, ok := LatestChange(ws, map[string][]codehost.BlameRange{}); ok {
		t.Error("没有追溯时说不出")
	}
}

func history(revs ...string) []Revision {
	out := make([]Revision, len(revs))
	for i, r := range revs {
		out[i] = Revision{Revision: r, FirstSeen: t0.Add(time.Duration(i) * 24 * time.Hour)}
	}
	return out
}

// 包含关系二分：最早一个包含改动的发布；按调用次数断言（⛔ 不按耗时）
func TestFirstContaining(t *testing.T) {
	order := []string{sha('a'), sha('b'), sha('c'), sha('d'), sha('e'), sha('f'), sha('g'), sha('h'), sha('i')}
	repo := &linearRepo{order: order}
	revs := history(order[0][:7], order[1][:7], order[2][:7], order[4][:7], order[5][:7], order[6][:7], order[7][:7], order[8][:7])
	// 改动是 d：第一个包含它的是 e（第 4 个发布，下标 3）
	got, err := FirstContaining(context.Background(), repo, "example-org/example-repo", order[3], revs)
	if err != nil || got.Basis != LiveHistory || got.Revision != order[4][:7] || !got.At.Equal(revs[3].FirstSeen) || got.From != order[2][:7] {
		t.Fatalf("第一个包含：%+v %v", got, err)
	}
	if repo.calls > 5 {
		t.Errorf("8 个发布最多 1 + 1 + 3 次比较，实际 %d 次", repo.calls)
	}
	// 改动早于有记录的最早一次发布
	repo.calls = 0
	got, _ = FirstContaining(context.Background(), repo, "example-org/example-repo", order[0], revs)
	if got.Basis != LiveBeforeHistory || !got.HistoryFrom.Equal(t0) || repo.calls != 0 {
		t.Errorf("早于记录（就是最早那个发布的提交，不用比较）：%+v %d", got, repo.calls)
	}
	// 线上的发布都不包含（改动不在线上）
	repo2 := &linearRepo{order: append(slices.Clone(order), sha('z'))}
	got, _ = FirstContaining(context.Background(), repo2, "example-org/example-repo", sha('z'), revs)
	if got.Basis != LiveNotInHistory {
		t.Errorf("不在线上：%+v", got)
	}
	// 比较失败：报错，⛔ 不当成「不包含」
	repo3 := &linearRepo{order: order, fail: errors.New("github compare: HTTP 502")}
	if _, err := FirstContaining(context.Background(), repo3, "example-org/example-repo", order[3], revs); err == nil {
		t.Error("比较失败要报错")
	}
	if _, err := FirstContaining(context.Background(), repo, "example-org/example-repo", order[3], nil); !errors.Is(err, ErrNoHistory) {
		t.Errorf("没有版本历史：%v", err)
	}
}

// 新旧判断：introduced / preexisting（三种原因）/ unknown
func TestDecide(t *testing.T) {
	change := &Change{Commit: codehost.Commit{SHA: sha('d'), Date: t0}}
	live := func(at time.Time) *LiveResult {
		return &LiveResult{Basis: LiveHistory, At: at, Revision: "eeeeeee", HistoryFrom: t0}
	}
	cases := []struct {
		name    string
		in      Input
		verdict string
		reasons []string
	}{
		{"上线之后才第一次出现", Input{Precise: true, Change: change, Live: live(t0.Add(time.Hour)), FirstSeen: t0.Add(2 * time.Hour)}, VerdictIntroduced, []string{}},
		{"上线一个月后才第一次出现（不设时限，照样算新引入）", Input{Precise: true, Change: change, Live: live(t0.Add(time.Hour)), FirstSeen: t0.Add(31 * 24 * time.Hour)}, VerdictIntroduced, []string{}},
		{"改动上线之前就有这种错误", Input{Precise: true, Change: change, Live: live(t0.Add(time.Hour)), FirstSeen: t0.Add(30 * time.Minute)}, VerdictPreexisting, []string{ReasonErrorBeforeChange}},
		{"代码早于记录、错误在记录之内", Input{Precise: true, Change: change, Live: &LiveResult{Basis: LiveBeforeHistory, HistoryFrom: t0}, FirstSeen: t0.Add(time.Hour)}, VerdictPreexisting, []string{ReasonCodeUnchangedSinceBeforeHistory}},
		{"代码与错误都早于记录", Input{Precise: true, Change: change, Live: &LiveResult{Basis: LiveBeforeHistory, HistoryFrom: t0}, FirstSeen: t0.Add(-time.Hour)}, VerdictUnknown, []string{ReasonHistoryTooShort}},
		{"分组比保留期还老、早于上线", Input{Precise: true, Change: change, Live: live(t0.Add(time.Hour)), FirstSeen: t0, FirstSeenFloor: true}, VerdictPreexisting, []string{ReasonErrorBeforeChange}},
		{"分组比保留期还老、晚于上线", Input{Precise: true, Change: change, Live: live(t0.Add(time.Hour)), FirstSeen: t0.Add(2 * time.Hour), FirstSeenFloor: true}, VerdictUnknown, []string{ReasonErrorGroupTooOld}},
		{"位置不精确（候选）", Input{Precise: false, Change: change, Live: live(t0), FirstSeen: t0}, VerdictUnknown, []string{ReasonLocationNotPrecise}},
		{"定位整个失败：带出定位的原因", Input{NotLocated: true, LocateReasons: []string{"no_code_source"}, FirstSeen: t0}, VerdictUnknown, []string{"no_code_source"}},
		{"定位整个失败、几个原因照列", Input{NotLocated: true, LocateReasons: []string{"no_stack", "search_no_match"}}, VerdictUnknown, []string{"no_stack", "search_no_match"}},
		{"有候选（不是定位失败）仍写只有候选", Input{NotLocated: false, LocateReasons: []string{"no_stack"}}, VerdictUnknown, []string{ReasonLocationNotPrecise}},
		{"样例跑的提交认不出：不判断", Input{Precise: true, RevisionUnknown: true, Change: change, Live: live(t0.Add(time.Hour)), FirstSeen: t0.Add(2 * time.Hour)}, VerdictUnknown, []string{ReasonRevisionUnknown}},
		{"追溯失败", Input{Precise: true, ChangeReason: ReasonGitHubRateLimited, Live: live(t0), FirstSeen: t0}, VerdictUnknown, []string{ReasonGitHubRateLimited}},
		{"改动不在线上", Input{Precise: true, Change: change, Live: &LiveResult{Basis: LiveNotInHistory}, FirstSeen: t0}, VerdictUnknown, []string{ReasonChangeNotLive}},
		{"没有版本历史", Input{Precise: true, Change: change, LiveReason: ReasonNoHistory, FirstSeen: t0}, VerdictUnknown, []string{ReasonNoHistory}},
		{"不知道第一次出现", Input{Precise: true, Change: change, Live: live(t0)}, VerdictUnknown, []string{ReasonFirstSeenUnknown}},
	}
	for _, c := range cases {
		got := Decide(c.in)
		if got.Verdict != c.verdict || !slices.Equal(got.Reasons, c.reasons) {
			t.Errorf("%s：%+v", c.name, got)
		}
	}
}

// 第一次出现之前最近两次发布：带进来几个提交、其中改了栈上自己的代码那几个文件的
func TestNearReleases(t *testing.T) {
	order := []string{sha('a'), sha('b'), sha('c'), sha('d')}
	repo := &linearRepo{order: order, files: map[string][]string{
		order[2][:7] + "..." + order[3][:7]: {"internal/a.go", "README.md"},
	}}
	revs := history(order[0][:7], order[1][:7], order[2][:7], order[3][:7])
	got := NearReleases(context.Background(), repo, "example-org/example-repo", revs, revs[3].FirstSeen.Add(time.Minute), []string{"internal/a.go", "internal/b.go"})
	if len(got) != 2 || got[0].ToRevision != order[3][:7] || got[0].Commits != 1 || !slices.Equal(got[0].TouchedStackFiles, []string{"internal/a.go"}) ||
		got[1].ToRevision != order[2][:7] || len(got[1].TouchedStackFiles) != 0 || !got[0].Compared {
		t.Errorf("最近两次发布：%+v", got)
	}
	// 第一次出现之后的发布不算
	if got := NearReleases(context.Background(), repo, "example-org/example-repo", revs, revs[1].FirstSeen.Add(time.Minute), nil); len(got) != 1 || got[0].ToRevision != order[1][:7] {
		t.Errorf("之后的不算：%+v", got)
	}
	repo.fail = fmt.Errorf("%w", codehost.ErrBudgetExhausted)
	if got := NearReleases(context.Background(), repo, "example-org/example-repo", revs, revs[3].FirstSeen, nil); len(got) != 2 || got[0].Compared {
		t.Errorf("比较失败：照列发布、标没比较：%+v", got)
	}
}
