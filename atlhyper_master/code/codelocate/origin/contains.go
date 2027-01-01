package origin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
)

// 改动什么时候上线的依据
const (
	LiveHistory       = "history"        // 版本历史里第一个包含它的发布
	LiveBeforeHistory = "before_history" // 有记录的最早一次发布就已经包含它（早于记录）
	LiveNotInHistory  = "not_in_history" // 有记录的发布都不包含它
)

// ErrNoHistory 没有版本历史（认不到工作负载，或还没记到）
var ErrNoHistory = errors.New("origin: 没有版本历史")

// Revision 版本历史里的一次发布：提交与第一次看到的时刻（按时间从旧到新给）
type Revision struct {
	Revision  string
	FirstSeen time.Time
}

// LiveResult 改动随哪次发布上线
type LiveResult struct {
	Basis       string
	At          time.Time // Basis = history 时：那次发布第一次看到的时刻
	Revision    string    // 那次发布的提交
	From        string    // 那次发布之前的提交
	HistoryFrom time.Time // 有记录的最早一次发布
}

// Comparer 比较两个提交（codehost.CodeHost 满足）
type Comparer interface {
	CompareCommits(ctx context.Context, repo, base, head string) (*codehost.Comparison, error)
}

// FirstContaining 按时间排好的各次发布里，最早一个包含 change 的（compare change...Rk 为 ahead / identical 即包含）。
// 历史按一条直线看（回滚会让结果偏早），二分查找：最多 2 + log2(发布数) 次比较；比较失败时报错（⛔ 不当成「不包含」）
func FirstContaining(ctx context.Context, cmp Comparer, repo, change string, revs []Revision) (LiveResult, error) {
	revs = dedupe(revs)
	if len(revs) == 0 {
		return LiveResult{}, ErrNoHistory
	}
	out := LiveResult{HistoryFrom: revs[0].FirstSeen}
	contains := func(i int) (bool, error) {
		r := revs[i].Revision
		if strings.HasPrefix(change, r) || strings.HasPrefix(r, change) {
			return true, nil
		}
		c, err := cmp.CompareCommits(ctx, repo, change, r)
		if errors.Is(err, codehost.ErrNotFound) {
			return false, nil // 这次发布的提交号在仓库里没有（版本号末尾只是形状像）：不算包含
		}
		if err != nil {
			return false, fmt.Errorf("比较 %s...%s: %w", change, r, err)
		}
		return c.Status == codehost.CompareAhead || c.Status == codehost.CompareIdentical, nil
	}
	first, err := contains(0)
	if err != nil {
		return LiveResult{}, err
	}
	if first {
		out.Basis = LiveBeforeHistory
		return out, nil
	}
	last := len(revs) - 1
	ok, err := contains(last)
	if err != nil {
		return LiveResult{}, err
	}
	if !ok {
		out.Basis = LiveNotInHistory
		return out, nil
	}
	lo, hi := 0, last // revs[lo] 不包含，revs[hi] 包含
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		ok, err := contains(mid)
		if err != nil {
			return LiveResult{}, err
		}
		if ok {
			hi = mid
		} else {
			lo = mid
		}
	}
	out.Basis, out.At, out.Revision, out.From = LiveHistory, revs[hi].FirstSeen, revs[hi].Revision, revs[lo].Revision
	return out, nil
}

// dedupe 去掉提交号为空的与和前一次相同的（同一个提交换了镜像摘要不算一次发布）
func dedupe(revs []Revision) []Revision {
	out := make([]Revision, 0, len(revs))
	for _, r := range revs {
		if !codehost.ValidSHA(r.Revision) || (len(out) > 0 && out[len(out)-1].Revision == r.Revision) {
			continue
		}
		out = append(out, r)
	}
	return out
}
