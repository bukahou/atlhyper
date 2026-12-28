package programaccess

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// 每次连接都问，允许过的也一样，GET 与表单都是；程序自己写的 prompt 不改变这件事。
// 不合规的（none、给了两次、写坏了的）仍由内核拒绝，⛔ 不因为改写变得合规
func TestAuthorize_AsksEveryTime(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	first, err := r.Continue(ctx, r.request(), r.alice)
	if err != nil || first.Prompt == nil {
		t.Fatalf("%+v %v", first, err)
	}
	if _, err := r.Allow(ctx, first.Prompt.Ticket, r.alice); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		send := func(query string) *url.URL {
			t.Helper()
			req := httptest.NewRequest(http.MethodGet, siteURL+"/oauth/authorize?"+query, nil)
			if method == http.MethodPost {
				req = httptest.NewRequest(method, siteURL+"/oauth/authorize", strings.NewReader(query))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			to, err := url.Parse(r.serve(req).Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			return to
		}
		for _, prompt := range []string{"", "login", "select_account", "consent", "login consent"} {
			to := send(r.authorizeQuery(func(q url.Values) {
				if prompt != "" {
					q.Set("prompt", prompt)
				}
			}))
			step, err := r.Continue(ctx, to.Query().Get(RequestParam), r.alice)
			if err != nil || step.Prompt == nil || step.RedirectURL != "" {
				t.Errorf("%s prompt=%q：允许过的没有再问：%+v %v", method, prompt, step, err)
			}
		}
		before := r.waiting()
		for what, query := range map[string]string{
			"none": r.authorizeQuery(func(q url.Values) { q.Set("prompt", "none") }), "none 和别的一起": r.authorizeQuery(func(q url.Values) { q.Set("prompt", "login none") }),
			"给了两次": r.authorizeQuery(func(q url.Values) { q["prompt"] = []string{"login", "login"} }), "写坏了": r.authorizeQuery(func(url.Values) {}) + "&prompt=%zz",
		} {
			to := send(query)
			if to.Query().Get("error") == "" && to.Query().Get(FailedParam) == "" || to.Query().Get("code") != "" {
				t.Errorf("%s %s：应当被拒，送去了 %s", method, what, to)
			}
		}
		if after := r.waiting(); after != before {
			t.Errorf("%s：被拒的留下了 %d 行", method, after-before)
		}
	}
}
