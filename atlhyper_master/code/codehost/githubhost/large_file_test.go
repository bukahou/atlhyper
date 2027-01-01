package githubhost

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/code/codehost"
)

const blobSHA = "89abcdef0123456789abcdef0123456789abcdef"

// contents 接口对超过 1 MB 的文件只给大小与 blob 的编号（encoding = none、content 为空）：按 blob 取原文，内容完整；
// 超过读取上限的不去取、超过 100 MB 的 GitHub 直接拒绝，都是「文件太大」；没有这个文件的仍是没有
func TestHost_ReadLargeFile(t *testing.T) {
	big := strings.Repeat("line\n", 300_000) // 1.5 MB
	var blobAccept string
	f := &fakeGitHub{rest: func(w http.ResponseWriter, r *http.Request) {
		file := func(size int) map[string]any {
			return map[string]any{"type": "file", "encoding": "none", "content": "", "size": size, "sha": blobSHA}
		}
		switch r.URL.Path {
		case "/repos/example-org/example-repo/contents/gen/large.go":
			writeJSON(w, file(len(big)))
		case "/repos/example-org/example-repo/contents/gen/huge.go":
			writeJSON(w, file(maxFileBytes+1))
		case "/repos/example-org/example-repo/contents/gen/refused.bin":
			w.WriteHeader(http.StatusForbidden)
			writeJSON(w, map[string]any{"message": "too large", "errors": []map[string]any{{"resource": "Blob", "field": "data", "code": "too_large"}}})
		case "/repos/example-org/example-repo/git/blobs/" + blobSHA:
			blobAccept = r.Header.Get("Accept")
			_, _ = w.Write([]byte(big))
		default:
			w.WriteHeader(http.StatusNotFound)
			writeJSON(w, map[string]any{"message": "Not Found"})
		}
	}}
	h := newHost(t, f)
	ctx := codehost.WithCallBudget(context.Background(), 10)
	got, err := h.ReadFile(ctx, "example-org/example-repo", "gen/large.go", sha)
	if err != nil || got.Content != big || got.Size != len(big) {
		t.Fatalf("1.5 MB 的读得到全文：%v", err)
	}
	if !strings.Contains(blobAccept, "raw") || codehost.CallsUsed(ctx) != 1 {
		t.Errorf("取原文多的那一次记进调用次数：Accept %q，记了 %d 次", blobAccept, codehost.CallsUsed(ctx))
	}
	before := f.hits.Load()
	if _, err := h.ReadFile(ctx, "example-org/example-repo", "gen/huge.go", sha); !errors.Is(err, codehost.ErrTooLarge) || f.hits.Load() != before+1 {
		t.Errorf("超过上限不去取原文：%v，发了 %d 次", err, f.hits.Load()-before)
	}
	if _, err := h.ReadFile(ctx, "example-org/example-repo", "gen/refused.bin", sha); !errors.Is(err, codehost.ErrTooLarge) {
		t.Errorf("GitHub 不给的：%v", err)
	}
	if _, err := h.ReadFile(ctx, "example-org/example-repo", "nope.go", sha); !errors.Is(err, codehost.ErrNotFound) || errors.Is(err, codehost.ErrTooLarge) {
		t.Errorf("没有这个文件：%v", err)
	}
	if _, err := h.ReadFile(codehost.WithCallBudget(context.Background(), 0), "example-org/example-repo", "gen/large.go", sha); !errors.Is(err, codehost.ErrBudgetExhausted) {
		t.Errorf("次数用完了不再取原文：%v", err)
	}
}
