package webui

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// 带参数的页面（/services/{ns}/{name} 这样的）每个只导出了一份，参数的位置写着占位 __ns__、__name__
// （atlhyper_web/src/lib/placeholder-params.ts）。这里按地址找到那一份，把占位换成地址里的值再发。
//
// 换进去的是经 escapeSegment 重新编码的值，不是地址里原来的写法：只剩字母、数字与 - . _ ~ %，
// 在 HTML、内联脚本里的字符串、RSC 数据（JSON，$ 开头的有别的意思）三处都只能是名字的一部分，收不掉标签、引号，也引不出别的东西。
// 页面用 decodeURIComponent 读回原来的名字。脚本的指纹按没换之前认出来的那几段算（见 serve），
// 就算换进去的东西能冒出一段新脚本，它也不在能跑的名单里

// placeholder 占位那一段：文件名里去掉 .html / .txt 之后整段都是它
var placeholder = regexp.MustCompile(`^__([A-Za-z][A-Za-z0-9]*)__$`)

// paramRoute 一个带参数的页面。清单由导出的文件名得出
type paramRoute struct {
	segments []string          // 占位的那几段是 __参数名__
	page     *asset            // 网页
	files    map[string]*asset // 页面自己取的数据："" = 整页的 .txt，其余是 __next.….txt 的文件名
}

func isParam(segment string) bool { return placeholder.MatchString(segment) }

// takeParamRoutes 从全部文件里挑出带参数的页面，连同它们的数据；挑走的从 assets 里删掉（只能经参数走到）
func takeParamRoutes(assets map[string]*asset) []*paramRoute {
	var routes []*paramRoute
	byPath := map[string]*paramRoute{}
	for file, a := range assets {
		if name, isPage := strings.CutSuffix(file, ".html"); isPage && slices.ContainsFunc(strings.Split(name, "/"), isParam) {
			r := &paramRoute{segments: strings.Split(name, "/"), page: a, files: map[string]*asset{}}
			routes, byPath[name] = append(routes, r), r
			delete(assets, file)
		}
	}
	for file, a := range assets {
		name := strings.TrimSuffix(file, ".txt")
		if r := byPath[name]; r != nil {
			r.files[""] = a
			delete(assets, file)
			continue
		}
		if i := strings.LastIndexByte(file, '/'); i >= 0 && byPath[file[:i]] != nil {
			byPath[file[:i]].files[file[i+1:]] = a
			delete(assets, file)
		}
	}
	// 都对得上时，靠前的那一段写明了的优先（与 Next 的次序一样）
	slices.SortFunc(routes, func(a, b *paramRoute) int {
		for i := range min(len(a.segments), len(b.segments)) {
			if pa, pb := isParam(a.segments[i]), isParam(b.segments[i]); pa != pb {
				if pb {
					return -1
				}
				return 1
			}
		}
		return slices.Compare(a.segments, b.segments)
	})
	return routes
}

// matchParamRoute 按地址找带参数的页面；没有时返回 nil。
// 最后一段以 .txt 结尾时有两种意思：页面自己来取数据，或者名字就是这样；看是不是浏览器在打开网页
func matchParamRoute(routes []*paramRoute, segments []string, wantsPage bool) resource {
	for _, r := range routes {
		n := len(r.segments)
		if len(segments) != n && len(segments) != n+1 || !r.matches(segments[:n]) {
			continue
		}
		f := &filled{contents: r.page, values: r.replacer(segments)}
		if len(segments) == n+1 {
			f.contents = r.files[segments[n]]
		} else if name, isText := strings.CutSuffix(segments[n-1], ".txt"); isText && name != "" && isParam(r.segments[n-1]) {
			f.byAccept = true
			if !wantsPage {
				f.contents, f.values = r.files[""], r.replacer(append(slices.Clone(segments[:n-1]), name))
			}
		}
		if f.contents != nil {
			return f
		}
	}
	return nil
}

func (r *paramRoute) matches(segments []string) bool {
	for i, want := range r.segments {
		if !isParam(want) && want != segments[i] {
			return false
		}
	}
	return true
}

// replacer 占位 → 地址里的值。一遍换完：值里恰好写着另一个占位时不会再被换
func (r *paramRoute) replacer(segments []string) *strings.Replacer {
	var pairs []string
	for i, s := range r.segments {
		if isParam(s) {
			pairs = append(pairs, s, escapeSegment(segments[i]))
		}
	}
	return strings.NewReplacer(pairs...)
}

// filled 换好参数的一份内容，每次要发时现换
type filled struct {
	contents *asset
	values   *strings.Replacer
	byAccept bool // 同一个地址，打开网页与取数据给的不一样
}

func (f *filled) serve(w http.ResponseWriter, r *http.Request, status int) {
	template, err := f.contents.read()
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	policy := ""
	if f.contents.policy != "" {
		scripts, err := inlineScripts(template) // 换之前认：换进去的东西变不出新的一段
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		for i := range scripts {
			scripts[i] = f.values.Replace(scripts[i])
		}
		policy = pagePolicy(scripts)
		w.Header().Set(policyHeader, policy)
	}
	body := f.values.Replace(template)
	w.Header().Set("Content-Type", f.contents.contentType)
	if f.byAccept {
		w.Header().Add("Vary", "Accept")
	}
	if cacheHeaders(w, r, status, etagOf(body, policy)) {
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(body)) // 写不出去 = 浏览器已经断开
	}
}
