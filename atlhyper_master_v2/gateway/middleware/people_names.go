package middleware

import (
	"context"
	"net/http"
)

// 库里记的「谁」给得到模型与通知，没有名字的人只写编号（database.User.Label）；网页的接口交出去时换成页面上的写法。

// PeopleNames 记着的「谁」在页面上怎么写（service.QueryUser 满足）：没有名字的人是邮箱，别的原样
type PeopleNames interface {
	NameForPages(ctx context.Context, recorded string) string
}

type peopleNamesKey struct{}

// WithPeopleNames 让这次请求的各接口换得了「谁」
func WithPeopleNames(names PeopleNames) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), peopleNamesKey{}, names)))
		})
	}
}

// NamesForPages 换写法的函数：一次请求里同一个人只查一次。没有接上时原样（编号）。⛔ 只给网页的接口用，不给模型与外部程序
func NamesForPages(ctx context.Context) func(recorded string) string {
	names, ok := ctx.Value(peopleNamesKey{}).(PeopleNames)
	if !ok || names == nil {
		return func(recorded string) string { return recorded }
	}
	known := map[string]string{}
	return func(recorded string) string {
		name, asked := known[recorded]
		if !asked {
			name = names.NameForPages(ctx, recorded)
			known[recorded] = name
		}
		return name
	}
}
