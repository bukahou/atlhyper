package tools

import (
	"context"
	"strings"
	"sync"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

// SeenCode 这一次调查里认得的仓库与提交：调查上下文里后端定位用的，加上读代码的工具读过的（都已过仓库范围与服务的代码来源）。
// 交报告时代码位置只能引用这里面的仓库，不给提交号时按这里面的提交
type SeenCode struct {
	mu   sync.Mutex
	refs []CodeRef
}

// CodeRef 一个仓库的一个提交（完整提交号；只知道仓库时为空）
type CodeRef struct{ Repo, SHA string }

type seenCodeKey struct{}

// SeenCodeIn 一次调查（toolkit.Run）里的那一份；run 为 nil 时给一份新的（谁也看不到）
func SeenCodeIn(run *toolkit.Run) *SeenCode {
	return run.Shared(seenCodeKey{}, func() any { return &SeenCode{} }).(*SeenCode)
}

func seenCodeOf(ctx context.Context) *SeenCode {
	return toolkit.RunShared(ctx, seenCodeKey{}, func() any { return &SeenCode{} }).(*SeenCode)
}

// Add 记下一个仓库的一个提交（重复的不记）
func (s *SeenCode) Add(repo, sha string) {
	if repo == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.refs {
		if strings.EqualFold(r.Repo, repo) && r.SHA == sha {
			return
		}
	}
	s.refs = append(s.refs, CodeRef{Repo: repo, SHA: sha})
}

// Repo 认不认得这个仓库（不分大小写）；认得时给库里写法与它的提交（按记下的先后，不含空的）
func (s *SeenCode) Repo(repo string) (name string, commits []string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.refs {
		if !strings.EqualFold(r.Repo, repo) {
			continue
		}
		name, ok = r.Repo, true
		if r.SHA != "" {
			commits = append(commits, r.SHA)
		}
	}
	return name, commits, ok
}
