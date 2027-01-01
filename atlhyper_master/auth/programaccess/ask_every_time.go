package programaccess

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// askEveryTime 每一次来连接都要人点允许，以前允许过的也一样。
//
// 内核默认允许过的程序不再问：打开授权地址，授权码就送出去了。有人在自己的 Claude 里点连接，把那个地址发给允许过 Claude 的人，
// 对方登录着打开它，就替发起的人连上了自己的账号。协议里 prompt=consent 就是「这次一定要问」，入口替每个请求写上它。
//
// 三种原样交给内核、由它拒绝：参数解不开的、prompt 给了不止一次的、带着 none（不许和人交互）的 —— 改写了反而会让不合规的请求变得合规。
// 续期不经过这里，已经连着的不受影响
func askEveryTime(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if r.ParseForm() == nil && mayRewritePrompt(r.Form) { // 内核读的就是这一份（地址里带的一起算）
				r.Form.Set("prompt", "consent")
			}
		} else if query, err := url.ParseQuery(r.URL.RawQuery); err == nil && mayRewritePrompt(query) {
			query.Set("prompt", "consent")
			r = r.Clone(r.Context())
			r.URL.RawQuery = query.Encode()
		}
		next.ServeHTTP(w, r)
	})
}

func mayRewritePrompt(parameters url.Values) bool {
	given := parameters["prompt"]
	return len(given) <= 1 && !slices.Contains(strings.Fields(parameters.Get("prompt")), "none")
}
