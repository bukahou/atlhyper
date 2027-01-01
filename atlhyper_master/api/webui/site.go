package webui

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"AtlHyper/common/httpgzip"
)

const (
	buildDir   = "_next" // Next 的产物目录
	hashedDir  = "_next/static/"
	packedExt  = ".gz" // 事先压好的
	homePage   = "index.html"
	notFoundPg = "404.html"
)

// contentTypes 页面里会有的文件类型。⛔ 不问系统的类型表：镜像里没有，本机的又各不相同
var contentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".txt":   "text/plain; charset=utf-8", // RSC 数据
	".js":    "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".woff2": "font/woff2",
}

// resource 一个地址对应的内容
type resource interface {
	serve(w http.ResponseWriter, r *http.Request, status int)
}

// site 编进来的全部页面，启动时列好；内容不常驻内存，要发时才从程序文件里读
type site struct {
	assets   map[string]*asset // 按文件的路径（去掉 .gz）
	routes   []*paramRoute     // 带参数的页面
	notFound *asset
}

// asset 原样发的一个文件
type asset struct {
	pages       fs.FS
	name        string // 在 pages 里的文件名
	packed      bool   // 内容是 gzip
	size        int64  // 文件的大小（压好的就是压过的大小）
	contentType string
	immutable   bool   // 文件名带内容的哈希：一年不变
	etag        string // immutable 的没有
	policy      string // 网页才有：内容安全策略，写明哪几段内联脚本能跑
}

func loadSite(pages fs.FS) (*site, error) {
	s := &site{assets: map[string]*asset{}}
	err := fs.WalkDir(pages, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		a, file, err := newAsset(pages, name, entry)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		s.assets[file] = a
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, needed := range []string{homePage, notFoundPg} {
		if s.assets[needed] == nil {
			return nil, fmt.Errorf("没有 %s", needed)
		}
	}
	s.notFound = s.assets[notFoundPg]
	s.routes = takeParamRoutes(s.assets)
	return s, nil
}

func newAsset(pages fs.FS, name string, entry fs.DirEntry) (a *asset, file string, err error) {
	info, err := entry.Info()
	if err != nil {
		return nil, "", err
	}
	file, packed := strings.CutSuffix(name, packedExt)
	a = &asset{pages: pages, name: name, packed: packed, size: info.Size(), contentType: contentTypes[path.Ext(file)], immutable: strings.HasPrefix(file, hashedDir)}
	if a.contentType == "" {
		return nil, "", fmt.Errorf("不认得这种文件")
	}
	if a.immutable {
		return a, file, nil
	}
	content, err := a.read()
	if err != nil {
		return nil, "", err
	}
	if path.Ext(file) == ".html" {
		scripts, err := inlineScripts(content)
		if err != nil {
			return nil, "", err
		}
		a.policy = pagePolicy(scripts)
	}
	a.etag = etagOf(content, a.policy)
	return a, file, nil
}

// etagOf 内容或网页的脚本限制变了才变。写成弱的：压过与没压的是同一份内容
func etagOf(content, policy string) string {
	sum := sha256.New()
	_, _ = io.WriteString(sum, policy+"\n"+content)
	return `W/"` + hex.EncodeToString(sum.Sum(nil)[:16]) + `"`
}

// find 按地址的各段找。wantsPage：浏览器在打开网页（不是页面自己在取数据）
func (s *site) find(segments []string, wantsPage bool) resource {
	file := strings.Join(segments, "/")
	switch {
	case file == "":
		return s.assets[homePage]
	case !slices.ContainsFunc(segments, func(segment string) bool { return strings.Contains(segment, "/") }): // 编码过的斜杠是名字的一部分，不是文件的路径
		// 网页只有不带 .html 的那一个地址；首页与 404 页不另有地址
		if a := s.assets[file]; a != nil && path.Ext(file) != ".html" {
			return a
		}
		if a := s.assets[file+".html"]; a != nil && a != s.notFound && file != "index" {
			return a
		}
	}
	if found := matchParamRoute(s.routes, segments, wantsPage); found != nil {
		return found
	}
	return nil
}

// read 解开后的内容
func (a *asset) read() (string, error) {
	f, err := a.open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return string(b), err
}

// open 解开后的内容，边读边解
func (a *asset) open() (io.ReadCloser, error) {
	f, err := a.pages.Open(a.name)
	if err != nil || !a.packed {
		return f, err
	}
	zr, err := gzip.NewReader(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return readCloser{zr, f}, nil
}

type readCloser struct {
	io.Reader
	io.Closer
}

func (a *asset) serve(w http.ResponseWriter, r *http.Request, status int) {
	h := w.Header()
	h.Set("Content-Type", a.contentType)
	if a.packed {
		h.Add("Vary", "Accept-Encoding")
	}
	if a.policy != "" {
		h.Set(policyHeader, a.policy)
	}
	if cacheHeaders(w, r, status, a.etag) {
		return
	}
	var body io.ReadCloser
	var err error
	if a.packed && !httpgzip.Accepts(r) {
		body, err = a.open()
	} else {
		body, err = a.pages.Open(a.name)
		h.Set("Content-Length", strconv.FormatInt(a.size, 10))
		if a.packed {
			h.Set("Content-Encoding", "gzip")
		}
	}
	if err != nil {
		h.Del("Content-Length")
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer body.Close()
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, body) // 写不出去 = 浏览器已经断开
	}
}

// cacheHeaders 写缓存的头；浏览器手上的就是这一份时回 304 并返回 true。etag 为空 = 文件名带哈希、一年不变。
// 网页另写明中间的代理不许改内容：有的 CDN 会往网页里加脚本、改写脚本标签，改过的与指纹对不上，整页就跑不起来。要先写好 Content-Type
func cacheHeaders(w http.ResponseWriter, r *http.Request, status int, etag string) (notModified bool) {
	h := w.Header()
	untouched := ""
	if h.Get("Content-Type") == contentTypes[".html"] {
		untouched = ", no-transform"
	}
	switch {
	case status != http.StatusOK:
		h.Set("Cache-Control", "no-store"+untouched)
		return false
	case etag == "":
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
		return false
	}
	h.Set("Cache-Control", "no-cache"+untouched)
	h.Set("ETag", etag)
	for _, held := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		if held = strings.TrimSpace(held); held == "*" || strings.TrimPrefix(held, "W/") == strings.TrimPrefix(etag, "W/") {
			w.WriteHeader(http.StatusNotModified)
			return true
		}
	}
	return false
}
