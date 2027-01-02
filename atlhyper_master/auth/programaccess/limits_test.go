package programaccess

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func (r *rig) authorizeQuery(change func(url.Values)) string {
	q := url.Values{"response_type": {"code"}, "client_id": {program}, "redirect_uri": {callback}, "resource": {siteURL + "/mcp"}, "state": {"s"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	change(q)
	return q.Encode()
}

func (r *rig) waiting() (n int) {
	r.t.Helper()
	if err := r.db.Conn.QueryRow(`SELECT COUNT(*) FROM idp_mcp_requests`).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// 参数有长度上限：正好够长的照常，长一个字节的不接，到允许页上说明，库里什么都不留。GET 与表单两种一样
func TestAuthorize_ParameterLengths(t *testing.T) {
	r := newRig(t)
	send := func(method, query string) string {
		req := httptest.NewRequest(http.MethodGet, siteURL+"/oauth/authorize?"+query, nil)
		if method == http.MethodPost {
			req = httptest.NewRequest(method, siteURL+"/oauth/authorize", strings.NewReader(query))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		to, err := url.Parse(r.serve(req).Header().Get("Location"))
		if err != nil || to.Path != PagePath {
			t.Fatalf("应当送去允许页：%v %v", to, err)
		}
		if failed := to.Query().Get(FailedParam); failed != "" {
			return failed
		}
		return "接了"
	}
	many := func(q url.Values) { // 每一个都不长，加起来长
		for i := range 5 {
			q.Set("more-"+strconv.Itoa(i), strings.Repeat("m", maxParameterBytes-50))
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		for _, c := range []struct {
			name   string
			change func(url.Values)
			want   string
		}{
			{"平常的", func(url.Values) {}, "接了"},
			{"state 正好够长", func(q url.Values) { q.Set("state", strings.Repeat("a", maxParameterBytes)) }, "接了"},
			{"state 太长", func(q url.Values) { q.Set("state", strings.Repeat("a", maxParameterBytes+1)) }, "invalid_request"},
			{"认不得的参数太长", func(q url.Values) { q.Set("whatever", strings.Repeat("a", maxParameterBytes+1)) }, "invalid_request"},
			{"重复的参数里第二个太长", func(q url.Values) { q["state"] = []string{"s", strings.Repeat("a", maxParameterBytes+1)} }, "invalid_request"},
			{"参数名太长", func(q url.Values) { q.Set(strings.Repeat("n", maxParameterBytes+1), "") }, "invalid_request"},
			{"加起来太长", many, "invalid_request"},
		} {
			before := r.waiting()
			got := send(method, r.authorizeQuery(c.change))
			if kept := r.waiting() - before; got != c.want || (kept == 1) != (c.want == "接了") {
				t.Errorf("%s %s：%s，留下 %d 行，应为 %s", method, c.name, got, kept, c.want)
			}
		}
	}
}

// 表单读不完整（写坏的 %）时不接着走：内核第二次读同一张表单不会再报错，会当成完整的
func TestAuthorize_BrokenForm(t *testing.T) {
	r := newRig(t)
	req := httptest.NewRequest(http.MethodPost, siteURL+"/oauth/authorize", strings.NewReader(r.authorizeQuery(func(url.Values) {})+"&prompt=%zz"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if to := r.serve(req).Header().Get("Location"); to != PagePath+"?failed=invalid_request" || r.waiting() != 0 {
		t.Errorf("送去 %q，留下 %d 行", to, r.waiting())
	}
}

// 等人点允许的请求有总数上限：满了不再留新的；过期的不占名额、当场清掉，不等内核一小时一次的清理
func TestAuthorize_WaitingRequestsAreBounded(t *testing.T) {
	r := newRig(t)
	fill := func(n int, expires time.Time) {
		t.Helper()
		tx, err := r.db.Conn.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		for i := range n {
			if _, err := tx.Exec(`INSERT INTO idp_mcp_requests (handle_hash, request, expires_at) VALUES (?, '/oauth/authorize?', ?)`, fmt.Sprintf("%d-%d", expires.Unix(), i), expires.Unix()); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	fill(maxWaiting-1, time.Now().Add(time.Minute))
	handle := r.request() // 最后一个名额
	refused := r.serve(httptest.NewRequest(http.MethodGet, siteURL+"/oauth/authorize?"+r.authorizeQuery(func(url.Values) {}), nil))
	if to := refused.Header().Get("Location"); !strings.HasPrefix(to, callback+"?") || !strings.Contains(to, "error=server_error") || r.waiting() != maxWaiting {
		t.Errorf("满了之后：送去 %q，留着 %d 个", to, r.waiting())
	}
	if _, err := r.Continue(context.Background(), handle, r.alice); err != nil {
		t.Errorf("已经留下的不受影响：%v", err)
	}
	if _, err := r.db.Conn.Exec(`UPDATE idp_mcp_requests SET expires_at = ?`, time.Now().Add(-time.Second).Unix()); err != nil {
		t.Fatal(err)
	}
	if r.request(); r.waiting() != 1 {
		t.Errorf("过期的没有当场清掉，留着 %d 个", r.waiting())
	}
}

// 去取程序的说明文件按来源限量：同一段 IPv6 /64 换着地址算一个来源，不会一直往外取
func TestAuthorize_FetchingDocumentsIsLimitedPerNetwork(t *testing.T) {
	r := newRig(t)
	for i := range 100 {
		query := r.authorizeQuery(func(q url.Values) { q.Set("client_id", program+"-"+strconv.Itoa(i)) })
		req := httptest.NewRequest(http.MethodGet, siteURL+"/oauth/authorize?"+query, nil)
		r.serve(req.WithContext(WithSource(req.Context(), "2001:db8:1:2::"+strconv.Itoa(i+1))))
	}
	one := r.site.Hits()
	req := httptest.NewRequest(http.MethodGet, siteURL+"/oauth/authorize?"+r.authorizeQuery(func(url.Values) {}), nil)
	r.serve(req.WithContext(WithSource(req.Context(), "203.0.113.7")))
	if one >= 100 || r.site.Hits() != one+1 {
		t.Errorf("一段 /64 换着地址取了 %d 次，别处再来一次之后 %d 次", one, r.site.Hits())
	}
}
