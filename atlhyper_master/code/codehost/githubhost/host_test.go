package githubhost

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

// fakeGitHub 假的 GitHub：REST 与 GraphQL 各一个处理函数，记下收到几次请求
type fakeGitHub struct {
	hits atomic.Int32
	rest func(w http.ResponseWriter, r *http.Request)
	gql  func(w http.ResponseWriter, r *http.Request)
}

func newHost(t *testing.T, f *fakeGitHub) *Host {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		if r.URL.Path == "/graphql" {
			f.gql(w, r)
			return
		}
		f.rest(w, r)
	}))
	t.Cleanup(srv.Close)
	h, err := NewGitHubCodeHost(srv.Client(), Options{RESTBaseURL: srv.URL + "/", GraphQLURL: srv.URL + "/graphql"})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// 目录树只留文件、带截断标记；读文件解 base64；比较带状态；404 = ErrNotFound
func TestHost_RESTReads(t *testing.T) {
	f := &fakeGitHub{rest: func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/example-org/example-repo/git/trees/"+sha && r.URL.Query().Get("recursive") == "1":
			writeJSON(w, map[string]any{"sha": sha, "truncated": true, "tree": []map[string]any{
				{"path": "internal", "type": "tree"}, {"path": "internal/shop/api.go", "type": "blob"}}})
		case r.URL.Path == "/repos/example-org/example-repo/contents/internal/shop/api.go" && r.URL.Query().Get("ref") == sha:
			writeJSON(w, map[string]any{"type": "file", "encoding": "base64", "size": 12, "path": "internal/shop/api.go",
				"content": base64.StdEncoding.EncodeToString([]byte("package shop"))})
		case r.URL.Path == "/repos/example-org/example-repo/compare/abc1234...def5678":
			writeJSON(w, map[string]any{"status": "ahead", "ahead_by": 2, "behind_by": 0, "total_commits": 3,
				"commits": []map[string]any{{"sha": "abc1234ffff", "html_url": "https://example.com/c", "commit": map[string]any{"message": "修 A\n细节", "author": map[string]any{"name": "dev-a", "date": "2026-12-01T00:00:00Z"}}}}})
		default:
			w.WriteHeader(http.StatusNotFound)
			writeJSON(w, map[string]any{"message": "Not Found"})
		}
	}}
	h := newHost(t, f)
	ctx := context.Background()
	tree, err := h.Tree(ctx, "example-org/example-repo", sha)
	if err != nil || !tree.Truncated || len(tree.Paths) != 1 || tree.Paths[0] != "internal/shop/api.go" {
		t.Fatalf("目录树：%+v %v", tree, err)
	}
	file, err := h.ReadFile(ctx, "example-org/example-repo", "internal/shop/api.go", sha)
	if err != nil || file.Content != "package shop" {
		t.Fatalf("读文件：%+v %v", file, err)
	}
	cmp, err := h.CompareCommits(ctx, "example-org/example-repo", "abc1234", "def5678")
	if err != nil || cmp.Status != codehost.CompareAhead || !cmp.Truncated || len(cmp.Commits) != 1 || cmp.Commits[0].Title() != "修 A" || cmp.Commits[0].Author != "dev-a" {
		t.Fatalf("比较：%+v %v", cmp, err)
	}
	if _, err := h.ReadFile(ctx, "example-org/example-repo", "nope.go", sha); !errors.Is(err, codehost.ErrNotFound) {
		t.Errorf("404：%v", err)
	}
	// 走出仓库的路径不发请求
	before := f.hits.Load()
	if _, err := h.ReadFile(ctx, "example-org/example-repo", "../secrets", sha); !errors.Is(err, codehost.ErrInvalid) || f.hits.Load() != before {
		t.Errorf("路径：%v", err)
	}
}

// REST 被限流：给出何时再试；限流期间 go-github 不再发请求
func TestHost_RESTRateLimited(t *testing.T) {
	reset := time.Now().Add(30 * time.Minute).Unix()
	f := &fakeGitHub{rest: func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Limit", "5000")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset, 10))
		w.Header().Set("X-RateLimit-Resource", "core")
		w.WriteHeader(http.StatusForbidden)
		writeJSON(w, map[string]any{"message": "API rate limit exceeded"})
	}}
	h := newHost(t, f)
	ctx := context.Background()
	_, err := h.Tree(ctx, "example-org/example-repo", sha)
	rl, ok := codehost.RateLimited(err)
	if !ok || rl.Resource != codehost.ResourceCore || rl.RetryAt.Unix() != reset {
		t.Fatalf("限流：%v", err)
	}
	if _, err := h.Tree(ctx, "example-org/example-repo", sha); err == nil || f.hits.Load() != 1 {
		t.Errorf("限流期间不再发请求：%d 次 %v", f.hits.Load(), err)
	}
}

// 按行追溯走 GraphQL：查询带变量（⛔ 不把路径拼进查询），结果按段给
func TestHost_BlameGraphQL(t *testing.T) {
	var gotBody string
	f := &fakeGitHub{gql: func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		writeJSON(w, map[string]any{"data": map[string]any{"repository": map[string]any{"object": map[string]any{"blame": map[string]any{"ranges": []map[string]any{
			{"startingLine": 1, "endingLine": 9, "commit": map[string]any{"oid": strings.Repeat("a", 40), "message": "初版", "url": "https://example.com/a", "committedDate": "2026-10-01T00:00:00Z", "author": map[string]any{"name": "dev-a", "date": "2026-10-01T00:00:00+09:00"}}},
			{"startingLine": 10, "endingLine": 12, "commit": map[string]any{"oid": strings.Repeat("b", 40), "message": "改 B", "url": "https://example.com/b", "committedDate": "2026-12-01T00:00:00Z", "author": map[string]any{"name": "dev-b", "date": "2026-12-01T00:00:00Z"}}},
		}}}}}})
	}}
	h := newHost(t, f)
	rs, err := h.Blame(context.Background(), "example-org/example-repo", sha, "internal/shop/api.go")
	if err != nil || len(rs) != 2 || rs[1].StartLine != 10 || rs[1].Commit.SHA != strings.Repeat("b", 40) || rs[1].Commit.Author != "dev-b" {
		t.Fatalf("追溯：%+v %v", rs, err)
	}
	var req struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.Unmarshal([]byte(gotBody), &req); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(req.Query, "blame(path: $path)") || strings.Contains(req.Query, "internal/shop") || req.Variables["path"] != "internal/shop/api.go" || req.Variables["oid"] != sha {
		t.Errorf("查询：%s %v", req.Query, req.Variables)
	}
}

// GraphQL 被限流（403 + Retry-After）：给出何时再试；之后不发请求
func TestHost_GraphQLRateLimited(t *testing.T) {
	f := &fakeGitHub{gql: func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"You have exceeded a secondary rate limit"}`))
	}}
	h := newHost(t, f)
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }
	_, err := h.Blame(context.Background(), "example-org/example-repo", sha, "a.go")
	rl, ok := codehost.RateLimited(err)
	if !ok || rl.Resource != codehost.ResourceGraphQL || !rl.RetryAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("限流：%v", err)
	}
	if _, err := h.Blame(context.Background(), "example-org/example-repo", sha, "a.go"); err == nil || f.hits.Load() != 1 {
		t.Errorf("限流期间不发请求：%d %v", f.hits.Load(), err)
	}
	now = now.Add(61 * time.Second)
	_, _ = h.Blame(context.Background(), "example-org/example-repo", sha, "a.go")
	if f.hits.Load() != 2 {
		t.Errorf("过了再试：%d", f.hits.Load())
	}
}
