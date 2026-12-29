package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

type countedNames struct{ asked int }

func (c *countedNames) NameForPages(_ context.Context, recorded string) string {
	c.asked++
	return map[string]string{"#7": "lin@example.com"}[recorded] + map[bool]string{true: recorded}[recorded != "#7"]
}

// 一次请求里同一个人只查一次；没有接上时照库里记的写（编号），不出错
func TestNamesForPages(t *testing.T) {
	names := &countedNames{}
	WithPeopleNames(names)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		name := NamesForPages(r.Context())
		for range 3 {
			if name("#7") != "lin@example.com" || name("bob") != "bob" {
				t.Errorf("%q %q", name("#7"), name("bob"))
			}
		}
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if names.asked != 2 {
		t.Errorf("问了 %d 次", names.asked)
	}
	if got := NamesForPages(t.Context())("#7"); got != "#7" {
		t.Errorf("没有接上：%q", got)
	}
}
