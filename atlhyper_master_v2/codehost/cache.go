package codehost

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"
)

// 缓存的上限与时长
const (
	cacheMaxEntries = 4096
	cacheMaxBytes   = 64 << 20
	// searchTTL 代码搜索按（仓库，词）缓存（搜的是默认分支，会变）
	searchTTL = time.Hour
	// entryOverhead 每条的固定开销（估算，用于总字节上限）
	entryOverhead = 64
)

// cachedHost 在 CodeHost 外面包一层：按内容寻址的结果（完整提交号定下的目录树、文件、追溯、提交、比较、从提交往回的列表）缓存到进程重启，
// 同时到达的相同调用只发一次；每次真正的调用记进这一次请求的调用上限（WithCallBudget）
type cachedHost struct {
	inner CodeHost
	cache *lru
	group singleflight.Group
	now   func() time.Time
}

// NewCachedCodeHost 包上缓存与调用上限
func NewCachedCodeHost(inner CodeHost) CodeHost {
	return &cachedHost{inner: inner, cache: newLRU(cacheMaxEntries, cacheMaxBytes), now: time.Now}
}

// cached 取缓存；没有时调用一次（同一个键同时只调用一次）并按需放进缓存。key 为空 = 不缓存（照样记调用次数）
func cached[T any](c *cachedHost, ctx context.Context, key string, ttl time.Duration, size func(T) int, call func(context.Context) (T, error)) (T, error) {
	var zero T
	if key != "" {
		if e, ok := c.cache.get(key, c.now()); ok {
			if e.err != nil {
				return zero, e.err
			}
			return e.val.(T), nil
		}
	}
	run := func() (any, error) {
		if err := takeCall(ctx); err != nil {
			return zero, err
		}
		v, err := call(ctx)
		if key != "" {
			switch {
			case err == nil:
				e := lruEntry{key: key, val: v, size: entryOverhead + len(key) + size(v)}
				if ttl > 0 {
					e.expires = c.now().Add(ttl)
				}
				c.cache.put(e)
			case (errors.Is(err, ErrNotFound) || errors.Is(err, ErrTooLarge)) && ttl == 0:
				c.cache.put(lruEntry{key: key, err: err, size: entryOverhead + len(key)})
			}
		}
		return v, err
	}
	if key == "" {
		v, err := run()
		return v.(T), err
	}
	v, err, _ := c.group.Do(key, run)
	return v.(T), err
}

func keyOf(parts ...string) string { return strings.Join(parts, "\x00") }

func (c *cachedHost) ResolveCommit(ctx context.Context, repo, ref string) (string, error) {
	if FullSHA(ref) {
		return ref, nil
	}
	key := ""
	if ValidSHA(ref) { // 短提交号对应的完整提交号不会变；分支名会变，不缓存
		key = keyOf("resolve", repo, ref)
	}
	return cached(c, ctx, key, 0, func(s string) int { return len(s) }, func(ctx context.Context) (string, error) {
		return c.inner.ResolveCommit(ctx, repo, ref)
	})
}

func (c *cachedHost) Tree(ctx context.Context, repo, sha string) (*Tree, error) {
	if !FullSHA(sha) {
		return nil, fmt.Errorf("%w: 目录树要完整提交号: %q", ErrInvalid, sha)
	}
	return cached(c, ctx, keyOf("tree", repo, sha), 0, func(t *Tree) int {
		n := 0
		for _, p := range t.Paths {
			n += len(p) + 16
		}
		return n
	}, func(ctx context.Context) (*Tree, error) { return c.inner.Tree(ctx, repo, sha) })
}

func (c *cachedHost) ReadFile(ctx context.Context, repo, path, ref string) (*File, error) {
	key := ""
	if FullSHA(ref) {
		key = keyOf("file", repo, ref, path)
	}
	return cached(c, ctx, key, 0, func(f *File) int { return len(f.Content) + len(f.Path) }, func(ctx context.Context) (*File, error) {
		return c.inner.ReadFile(ctx, repo, path, ref)
	})
}

func (c *cachedHost) Blame(ctx context.Context, repo, sha, path string) ([]BlameRange, error) {
	if !FullSHA(sha) {
		return nil, fmt.Errorf("%w: 按行追溯要完整提交号: %q", ErrInvalid, sha)
	}
	return cached(c, ctx, keyOf("blame", repo, sha, path), 0, func(rs []BlameRange) int {
		n := 0
		for _, r := range rs {
			n += 64 + len(r.Commit.Message) + len(r.Commit.URL) + len(r.Commit.Author)
		}
		return n
	}, func(ctx context.Context) ([]BlameRange, error) { return c.inner.Blame(ctx, repo, sha, path) })
}

func (c *cachedHost) GetCommit(ctx context.Context, repo, sha string) (*CommitDetail, error) {
	key := ""
	if FullSHA(sha) {
		key = keyOf("commit", repo, sha)
	}
	return cached(c, ctx, key, 0, func(d *CommitDetail) int {
		n := len(d.Message) + len(d.URL)
		for _, f := range d.Files {
			n += len(f.Path) + len(f.PreviousPath) + len(f.Patch) + 32
		}
		return n
	}, func(ctx context.Context) (*CommitDetail, error) { return c.inner.GetCommit(ctx, repo, sha) })
}

func (c *cachedHost) CompareCommits(ctx context.Context, repo, base, head string) (*Comparison, error) {
	key := ""
	if FullSHA(base) && FullSHA(head) {
		key = keyOf("compare", repo, base, head)
	}
	return cached(c, ctx, key, 0, func(cmp *Comparison) int {
		n := 0
		for _, x := range cmp.Commits {
			n += len(x.Message) + len(x.URL) + 64
		}
		for _, f := range cmp.Files {
			n += len(f.Path) + len(f.Patch) + 32
		}
		return n
	}, func(ctx context.Context) (*Comparison, error) { return c.inner.CompareCommits(ctx, repo, base, head) })
}

func (c *cachedHost) ListCommits(ctx context.Context, repo string, q CommitQuery) ([]Commit, error) {
	key := ""
	if FullSHA(q.Ref) && q.Since.IsZero() && q.Until.IsZero() { // 从一个提交往回的历史不会变
		key = keyOf("commits", repo, q.Ref, q.Path, fmt.Sprint(q.Limit))
	}
	return cached(c, ctx, key, 0, func(cs []Commit) int {
		n := 0
		for _, x := range cs {
			n += len(x.Message) + len(x.URL) + 64
		}
		return n
	}, func(ctx context.Context) ([]Commit, error) { return c.inner.ListCommits(ctx, repo, q) })
}

func (c *cachedHost) SearchCode(ctx context.Context, repo, query string) ([]CodeSearchResult, error) {
	return cached(c, ctx, keyOf("search", repo, query), searchTTL, func(rs []CodeSearchResult) int {
		n := 0
		for _, r := range rs {
			n += len(r.Path) + len(r.Content)
		}
		return n
	}, func(ctx context.Context) ([]CodeSearchResult, error) { return c.inner.SearchCode(ctx, repo, query) })
}

// IsPrivateRepo 不在这里缓存（仓库范围那一层有 10 分钟的可见性缓存），只记调用次数
func (c *cachedHost) IsPrivateRepo(ctx context.Context, repo string) (bool, error) {
	if err := takeCall(ctx); err != nil {
		return false, err
	}
	return c.inner.IsPrivateRepo(ctx, repo)
}
