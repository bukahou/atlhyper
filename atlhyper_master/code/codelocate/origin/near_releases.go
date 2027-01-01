package origin

import (
	"context"
	"slices"
	"sync"
	"time"
)

// NearReleaseCount 第一次出现之前看最近几次发布
const NearReleaseCount = 2

// Release 一次发布（版本历史里相邻两个提交）带进来的改动
type Release struct {
	At                       time.Time
	FromRevision, ToRevision string
	Commits                  int
	// TouchedStackFiles 其中改了栈上自己的代码那几个文件的（「出错那一行没改，但同一个调用链上别的文件刚改过」）
	TouchedStackFiles []string
	// Compared 比较成功了（失败时 Commits 与 TouchedStackFiles 为空）
	Compared bool
}

// NearReleases 第一次出现之前（含同一时刻）最近 NearReleaseCount 次发布，新的在前；旁证，不改结论
func NearReleases(ctx context.Context, cmp Comparer, repo string, revs []Revision, firstSeen time.Time, stackFiles []string) []Release {
	revs = dedupe(revs)
	out := []Release{}
	for i := len(revs) - 1; i >= 1 && len(out) < NearReleaseCount; i-- {
		if revs[i].FirstSeen.After(firstSeen) {
			continue
		}
		out = append(out, Release{At: revs[i].FirstSeen, FromRevision: revs[i-1].Revision, ToRevision: revs[i].Revision, TouchedStackFiles: []string{}})
	}
	var wg sync.WaitGroup
	for i := range out { // 各次发布互不相干，一起比
		wg.Go(func() { out[i].compare(ctx, cmp, repo, stackFiles) })
	}
	wg.Wait()
	return out
}

// compare 这次发布带进来几个提交、动没动栈上的文件；比不了时照旧列出（Compared 为假）
func (r *Release) compare(ctx context.Context, cmp Comparer, repo string, stackFiles []string) {
	c, err := cmp.CompareCommits(ctx, repo, r.FromRevision, r.ToRevision)
	if err != nil {
		return
	}
	r.Compared, r.Commits = true, len(c.Commits)
	for _, f := range c.Files {
		if slices.Contains(stackFiles, f.Path) && !slices.Contains(r.TouchedStackFiles, f.Path) {
			r.TouchedStackFiles = append(r.TouchedStackFiles, f.Path)
		}
	}
}
