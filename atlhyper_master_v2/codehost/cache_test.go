package codehost

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const shaA = "0123456789abcdef0123456789abcdef01234567"

// countingHost 记下每种调用调了几次
type countingHost struct {
	CodeHost
	calls    map[string]int
	notFound bool
}

func (h *countingHost) hit(op string) {
	if h.calls == nil {
		h.calls = map[string]int{}
	}
	h.calls[op]++
}

func (h *countingHost) Tree(_ context.Context, _, sha string) (*Tree, error) {
	h.hit("tree")
	return &Tree{SHA: sha, Paths: []string{"a/b.go"}}, nil
}

func (h *countingHost) ReadFile(_ context.Context, _, path, ref string) (*File, error) {
	h.hit("file")
	if h.notFound {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, path)
	}
	return &File{Path: path, Ref: ref, Content: "x"}, nil
}

func (h *countingHost) ResolveCommit(_ context.Context, _, ref string) (string, error) {
	h.hit("resolve")
	return shaA, nil
}

func (h *countingHost) SearchCode(context.Context, string, string) ([]CodeSearchResult, error) {
	h.hit("search")
	return []CodeSearchResult{{Path: "a/b.go"}}, nil
}

func newTestCache(inner CodeHost, now *time.Time) *cachedHost {
	c := NewCachedCodeHost(inner).(*cachedHost)
	c.now = func() time.Time { return *now }
	return c
}

// 按完整提交号的结果只取一次；分支名、短提交号的不当成按内容寻址
func TestCached_ContentAddressedOnce(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	inner := &countingHost{}
	c := newTestCache(inner, &now)
	ctx := context.Background()
	for range 3 {
		if _, err := c.Tree(ctx, "example-org/example-repo", shaA); err != nil {
			t.Fatal(err)
		}
		if _, err := c.ReadFile(ctx, "example-org/example-repo", "a/b.go", shaA); err != nil {
			t.Fatal(err)
		}
	}
	if inner.calls["tree"] != 1 || inner.calls["file"] != 1 {
		t.Errorf("按提交号缓存：%v", inner.calls)
	}
	// 对照：按分支读每次都问
	for range 2 {
		_, _ = c.ReadFile(ctx, "example-org/example-repo", "a/b.go", "main")
	}
	if inner.calls["file"] != 3 {
		t.Errorf("按分支不缓存：%v", inner.calls)
	}
	if _, err := c.Tree(ctx, "example-org/example-repo", "abc1234"); !errors.Is(err, ErrInvalid) || inner.calls["tree"] != 1 {
		t.Errorf("目录树要完整提交号：%v %v", err, inner.calls)
	}
	// 完整提交号不用问；短提交号问一次后缓存
	if s, _ := c.ResolveCommit(ctx, "example-org/example-repo", shaA); s != shaA || inner.calls["resolve"] != 0 {
		t.Errorf("完整提交号：%v", inner.calls)
	}
	for range 2 {
		_, _ = c.ResolveCommit(ctx, "example-org/example-repo", "abc1234")
	}
	if inner.calls["resolve"] != 1 {
		t.Errorf("短提交号：%v", inner.calls)
	}
}

// 按提交号「没有这个文件」也不会变：缓存；搜索按（仓库，词）缓存 1 小时
func TestCached_NotFoundAndSearchTTL(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	inner := &countingHost{notFound: true}
	c := newTestCache(inner, &now)
	ctx := context.Background()
	for range 2 {
		if _, err := c.ReadFile(ctx, "example-org/example-repo", "nope.go", shaA); !errors.Is(err, ErrNotFound) {
			t.Fatalf("没有：%v", err)
		}
	}
	if inner.calls["file"] != 1 {
		t.Errorf("没有也缓存：%v", inner.calls)
	}
	_, _ = c.SearchCode(ctx, "example-org/example-repo", "CheckoutHandler")
	now = now.Add(59 * time.Minute)
	_, _ = c.SearchCode(ctx, "example-org/example-repo", "CheckoutHandler")
	if inner.calls["search"] != 1 {
		t.Errorf("1 小时内：%v", inner.calls)
	}
	now = now.Add(2 * time.Minute)
	_, _ = c.SearchCode(ctx, "example-org/example-repo", "CheckoutHandler")
	if inner.calls["search"] != 2 {
		t.Errorf("过了 1 小时再问：%v", inner.calls)
	}
}

// 调用上限：真正调用才算，缓存命中不算；用完后不再调用
func TestCached_CallBudget(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	inner := &countingHost{}
	c := newTestCache(inner, &now)
	ctx := WithCallBudget(context.Background(), 2)
	if _, err := c.Tree(ctx, "example-org/example-repo", shaA); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Tree(ctx, "example-org/example-repo", shaA); err != nil { // 命中
		t.Fatal(err)
	}
	if _, err := c.ReadFile(ctx, "example-org/example-repo", "a/b.go", shaA); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReadFile(ctx, "example-org/example-repo", "c/d.go", shaA); !errors.Is(err, ErrBudgetExhausted) {
		t.Errorf("第三次真正的调用：%v", err)
	}
	if inner.calls["tree"]+inner.calls["file"] != 2 || CallsUsed(ctx) != 2 {
		t.Errorf("调用次数：%v %d", inner.calls, CallsUsed(ctx))
	}
	// 用完后缓存命中照样给
	if _, err := c.ReadFile(ctx, "example-org/example-repo", "a/b.go", shaA); err != nil {
		t.Errorf("命中不算：%v", err)
	}
}

// 条数与总字节都有上限，先丢最久没用的
func TestLRU_Evicts(t *testing.T) {
	c := newLRU(2, 100)
	now := time.Now()
	c.put(lruEntry{key: "a", val: 1, size: 10})
	c.put(lruEntry{key: "b", val: 2, size: 10})
	c.get("a", now)
	c.put(lruEntry{key: "c", val: 3, size: 10})
	if _, ok := c.get("b", now); ok {
		t.Error("最久没用的 b 应丢掉")
	}
	if _, ok := c.get("a", now); !ok {
		t.Error("刚用过的 a 留着")
	}
	c.put(lruEntry{key: "big", val: 4, size: 95})
	if c.len() != 1 {
		t.Errorf("总字节超了：%d 条", c.len())
	}
	c.put(lruEntry{key: "huge", val: 5, size: 101})
	if _, ok := c.get("huge", now); ok {
		t.Error("比上限还大的不放")
	}
}

func TestCleanPath(t *testing.T) {
	for _, ok := range []string{"a.go", "src/main/java/A.java", "/internal/x.go/", "dir with space/a.go"} {
		if _, err := CleanPath(ok, false); err != nil {
			t.Errorf("%q 应合格：%v", ok, err)
		}
	}
	for _, bad := range []string{"", "../x", "a/../b", "a//b", "./a", "a\\b", "a/\x00", "a/\tb"} {
		if _, err := CleanPath(bad, false); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q 应不合格：%v", bad, err)
		}
	}
	if p, err := CleanPath("", true); err != nil || p != "" {
		t.Errorf("仓库根：%q %v", p, err)
	}
	if _, _, err := SplitRepo("a/b/c"); !errors.Is(err, ErrInvalid) {
		t.Errorf("仓库名：%v", err)
	}
	if !ValidSHA("abc1234") || ValidSHA("ABC1234") || ValidSHA("abc12") || !FullSHA(shaA) || FullSHA(strings.Repeat("a", 39)) {
		t.Error("提交号")
	}
}
