package webui

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// 三种内容都换成地址里的值，编码过的写法：HTML 里的数据、整页的 .txt、分段的 __next.*.txt
func TestParams_FilledInAllThreeForms(t *testing.T) {
	h := newTestHandler(t)
	for path, want := range map[string]string{
		"/services/shop/checkout":                  page("service", bootScript, strings.NewReplacer("__ns__", "shop", "__name__", "checkout").Replace(serviceData)),
		"/services/shop/checkout.txt":              `0:{"c":["","services","shop","checkout"],"f":[["ns","shop","d"],["name","checkout","d"]]}`,
		"/services/shop/checkout/__next._tree.txt": `0:{"tree":{"name":"ns","paramKey":"shop","slots":{"name":"name","paramKey":"checkout"}}}`,
		"/services/shop/checkout/__next.$d$ns.txt": `0:"segment"`,
		"/incidents/inc-1":                         page("incident", bootScript, `self.__next_f.push([1,"inc-1"])`),
		"/incidents/inc-1.txt":                     `0:["inc-1"]`,
	} {
		if rec := get(t, h, path); rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("%s 得到 %d\n%s\n要\n%s", path, rec.Code, rec.Body, want)
		}
	}
	for _, path := range []string{"/services/shop/checkout/more", "/services/shop/checkout/__next._none.txt", "/incidents/a/b"} {
		if rec := get(t, h, path); rec.Code != http.StatusNotFound {
			t.Errorf("%s 得到 %d", path, rec.Code)
		}
	}
}

// 没有参数的页面优先；名字恰好和它们一样的命名空间照样打得开
func TestParams_LiteralPagesFirst(t *testing.T) {
	h := newTestHandler(t)
	if body := get(t, h, "/services/map").Body.String(); !strings.Contains(body, "<title>map</title>") {
		t.Errorf("/services/map 给了 %s", body)
	}
	if body := get(t, h, "/services/map/checkout.txt").Body.String(); !strings.Contains(body, `["","services","map","checkout"]`) {
		t.Errorf("命名空间叫 map 的服务给了 %s", body)
	}
}

// 真名字里合法的字符不误伤：页面解开之后就是原来的名字，三种内容里写的是同一个
func TestParams_RealNames(t *testing.T) {
	h := newTestHandler(t)
	for _, name := range []string{"checkout", "结账服务", "お会計", "svc.v2.example.com", "ns:name", "team/checkout", "a b", "100%", "a+b", "a&b=c", "user@host", "it's", "(x)!*", "$ref", "~tilde", "__name__", "__ns__", "x.txt.gz"} {
		t.Run(name, func(t *testing.T) {
			// 页面自己的链接用 encodeURIComponent，另有人手写的地址
			for _, path := range []string{"/services/shop/" + url.PathEscape(name), "/services/shop/" + escapeSegment(name)} {
				body := get(t, h, path, "Accept", "text/html").Body.String()
				if got := namesInPage(t, body); got != ("shop|" + name) {
					t.Errorf("%s 的页面里是 %q", path, got)
				}
			}
			tree := get(t, h, "/services/shop/"+escapeSegment(name)+"/__next._tree.txt").Body.String()
			if !strings.Contains(tree, `"paramKey":"`+escapeSegment(name)+`"`) {
				t.Errorf("分段的数据里是 %s", tree)
			}
		})
	}
}

// 名字以 .txt 结尾：浏览器打开的是网页，页面自己取的是数据
func TestParams_NameEndingInTxt(t *testing.T) {
	h := newTestHandler(t)
	opened := get(t, h, "/services/shop/notes.txt", "Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	if got := namesInPage(t, opened.Body.String()); got != "shop|notes.txt" {
		t.Errorf("打开的是 %q", got)
	}
	fetched := get(t, h, "/services/shop/notes.txt", "Accept", "*/*")
	if !strings.Contains(fetched.Body.String(), `["","services","shop","notes"]`) || !strings.HasPrefix(fetched.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("取到的是 %s", fetched.Body)
	}
	for _, rec := range []*httptest.ResponseRecorder{opened, fetched} {
		if !strings.Contains(strings.Join(rec.Header().Values("Vary"), ","), "Accept,") && rec.Header().Values("Vary")[0] != "Accept" {
			t.Errorf("同一个地址两种内容，没有写明按 Accept 分：%v", rec.Header().Values("Vary"))
		}
	}
}

// namesInPage 像浏览器一样读这一页：解析 HTML、取出第二段内联脚本、解开里面的 JSON，返回「命名空间|名字」（解码后）
func namesInPage(t *testing.T, body string) string {
	t.Helper()
	scripts := inlineScriptsAsBrowser(t, body)
	if len(scripts) != 2 {
		t.Fatalf("内联脚本有 %d 段，应为 2 段：%s", len(scripts), body)
	}
	raw, ok := strings.CutPrefix(scripts[1], "self.__next_f.push(")
	raw, ok2 := strings.CutSuffix(raw, ")")
	var pushed []any
	if err := json.Unmarshal([]byte(raw), &pushed); !ok || !ok2 || err != nil || len(pushed) != 2 {
		t.Fatalf("第二段脚本不再是一份数据：%v %s", err, scripts[1])
	}
	var data struct {
		C []string   `json:"c"`
		F [][]string `json:"f"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(pushed[1].(string), "0:")), &data); err != nil || len(data.C) != 4 || len(data.F) != 2 {
		t.Fatalf("数据的样子变了：%v %s", err, pushed[1])
	}
	if data.F[0][1] != data.C[2] || data.F[1][1] != data.C[3] {
		t.Errorf("两处写的不一样：%v %v", data.C, data.F)
	}
	ns, err1 := url.PathUnescape(data.C[2])
	name, err2 := url.PathUnescape(data.C[3])
	if err1 != nil || err2 != nil {
		t.Fatalf("解不开：%v", data.C)
	}
	return ns + "|" + name
}

// scriptElement 浏览器认脚本的办法：收尾标签不分大小写，后面可以跟空白或斜杠
var scriptElement = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script[\s/>]`)

// inlineScriptsAsBrowser 这一页里没有 src 的脚本，每段的内容
func inlineScriptsAsBrowser(t *testing.T, body string) []string {
	t.Helper()
	var found []string
	for _, m := range scriptElement.FindAllStringSubmatch(body, -1) {
		if !strings.Contains(m[1], "src=") {
			found = append(found, m[2])
		}
	}
	return found
}

// attacks 想从地址里带进脚本、撑坏数据、读到别的文件的写法（解码后的样子）
var attacks = map[string]string{
	"收掉脚本再开一段":      `</script><script>alert(1)</script>`,
	"大写的收尾":         `</SCRIPT ><img src=x onerror=alert(1)>`,
	"注释":            `<!--<script>`,
	"收掉引号":          `"]);alert(1);//`,
	"收掉里层引号":        `\"]}"]);alert(1);//`,
	"反斜杠":           `\`,
	"反斜杠收尾":         `checkout\`,
	"单引号与反引号":       "';alert(1)//`${alert(1)}`",
	"JS 的换行符":       "a\u2028alert(1)\u2029",
	"RSC 的引用":       `$undefined`,
	"RSC 的模块行":      `$L1`,
	"HTML 实体":       `&quot;&lt;script&gt;`,
	"带斜杠的上级目录":      `../../etc/passwd`,
	"Windows 的上级目录": `..\..\etc`,
	"已经编过一层的":       `%3C/script%3E`,
	"UTF-7":         `+ADw-script+AD4-`,
	"占位本身":          `__name__`,
	"空格与制表之外的空白":    "a\u00a0b\ufeff",
}

var harmless = regexp.MustCompile(`^[A-Za-z0-9._~%-]*$`)

// 攻击的写法只能当成一个名字：页面的脚本段数不变、每段的指纹都在限制里、数据解开后就是那个名字；发出去的字符没有一个在三种内容里有别的意思
func TestParams_AttacksStayNames(t *testing.T) {
	h := newTestHandler(t)
	for what, value := range attacks {
		t.Run(what, func(t *testing.T) {
			if got := escapeSegment(value); !harmless.MatchString(got) {
				t.Errorf("写进页面的是 %q", got)
			}
			path := "/services/" + url.PathEscape(value) + "/" + url.PathEscape(value)
			rec := get(t, h, path, "Accept", "text/html")
			if rec.Code != http.StatusOK {
				t.Fatalf("得到 %d", rec.Code)
			}
			if got := namesInPage(t, rec.Body.String()); got != value+"|"+value {
				t.Errorf("页面里是 %q", got)
			}
			allowed := rec.Header().Get("Content-Security-Policy")
			for _, script := range inlineScriptsAsBrowser(t, rec.Body.String()) {
				if sum := sha256.Sum256([]byte(script)); !strings.Contains(allowed, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
					t.Errorf("这段脚本的指纹不在限制里：%s", script)
				}
			}
			for _, form := range []string{".txt", "/__next._tree.txt"} {
				text := get(t, h, path+form).Body.String()
				if stripped := strings.ReplaceAll(text, escapeSegment(value), ""); strings.ContainsAny(stripped, "<>\\'`$") {
					t.Errorf("%s 里混进了别的字符：%s", form, text)
				}
				if !json.Valid([]byte(strings.TrimPrefix(text, "0:"))) {
					t.Errorf("%s 不再是一份 JSON：%s", form, text)
				}
			}
		})
	}
}

// 不可能是名字的：控制字符、换行、非 UTF-8、超长、编码写坏的 —— 回 404 的那一页，里面没有地址里的东西
func TestParams_NotNames(t *testing.T) {
	h := newTestHandler(t)
	clean := get(t, h, "/no-such-page").Body.String()
	for what, segment := range map[string]string{
		"换行": "a%0Ab", "回车": "a%0D%0ASet-Cookie:x", "空字符": "a%00", "删除符": "a%7F", "C1 控制符": "a%C2%85b",
		"非 UTF-8": "%FF%FE", "拆开的 UTF-8": "%E4%B8", "超长": strings.Repeat("a", 1025), "超长的中文": strings.Repeat("%E4%B8%AD", 342), "上级目录": "%2E%2E",
	} {
		for _, path := range []string{"/services/shop/" + segment, "/services/" + segment + "/x.txt", "/incidents/" + segment} {
			if rec := get(t, h, path); rec.Code != http.StatusNotFound || rec.Body.String() != clean {
				t.Errorf("%s：%s 得到 %d %s", what, path, rec.Code, rec.Body)
			}
		}
	}
	if rec := get(t, h, "/incidents/"+strings.Repeat("a", 1024)); rec.Code != http.StatusOK {
		t.Errorf("正好到上限的得到 %d", rec.Code)
	}
}
