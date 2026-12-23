// Package probe 外部探测：定时从外面打开集群的对外域名，记下域名解析、建立连接、加密握手、等到回应各用了多久、
// 状态码与证书到期时间，以 OpenTelemetry 指标发给采集器（进 ClickHouse，与其它信号一样查）。
//
// 只打路由资源（HTTPRoute / Ingress）里出现的域名：Master 上的配置只能改路径、期望与间隔，
// 不能添加任意地址 —— Agent 不被当成任意地址的代理（G9）。
package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/probe"
)

// maxBodyRead 读回应体的上限：只为把这次请求走完，不关心内容
const maxBodyRead = 64 << 10

// maxHeaderValue 记下的回应头取值的上限（字节）：只为认出是谁回的，不留整段
const maxHeaderValue = 64

// Result 一次探测的结果
type Result struct {
	Host       string
	Scheme     string // 用哪种方式打开的：probe.SchemeHTTPS / probe.SchemeHTTP
	Path       string
	At         time.Time
	Phases     probe.Phases // 毫秒；没走到的段为 0
	TotalMs    float64
	StatusCode int    // 没收到回应为 0
	ErrorType  string // 收到回应为空串
	// Server / ContentType 回应头里的 Server 与内容类型（只取媒体类型，不含 charset 等参数），各截到 maxHeaderValue 字节：
	// 分清这个状态码是谁回的（网关自己回的与应用回的，这两项一般不同）。收到回应时才有意义，回应里没有这个头为空串
	Server      string
	ContentType string
	// CertNotAfter 握手拿到的证书到期时间；没完成握手为零值
	CertNotAfter time.Time
	// Secured 握手成功（证书校验过了）：这个域名从外面有能用的 https。RedirectsToHTTPS 回应是跳转，目标是同一个域名的 https
	// （跳到别的域名的不算：只有 http 的入口也会跳到别处的登录页）
	Secured          bool
	RedirectsToHTTPS bool
}

// Prober 打开一个地址；scheme 是 probe.SchemeHTTPS 或 probe.SchemeHTTP
type Prober interface {
	Probe(ctx context.Context, scheme, host, path string) Result
}

// httpProber 每次新建连接（关掉连接复用），四段耗时才是从零开始的；不跟随跳转（3xx 本身就是结果）；不走环境变量里的代理
type httpProber struct {
	client    *http.Client
	userAgent string
	now       func() time.Time
}

// NewHTTPProber 创建探测器；timeout 是一次探测的上限（含读回应体）。证书按系统的根证书校验
func NewHTTPProber(timeout time.Duration) Prober {
	return newHTTPProber(timeout, nil)
}

// newHTTPProber tlsConfig 为 nil 时用默认（测试里换成信任测试服务器的根证书）
func newHTTPProber(timeout time.Duration, tlsConfig *tls.Config) *httpProber {
	transport := &http.Transport{
		Proxy:                 nil,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       tlsConfig,
	}
	return &httpProber{
		client: &http.Client{
			Transport:     transport,
			Timeout:       timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		userAgent: "AtlHyper-Probe/" + buildinfo.Version(),
		now:       time.Now,
	}
}

// marks 一次请求各段的时刻
type marks struct {
	dnsStart, dnsDone         time.Time
	connectStart, connectDone time.Time
	tlsStart, tlsDone         time.Time
	wrote, firstByte          time.Time
	certNotAfter              time.Time
}

// traceMarks httptrace 回调记下的时刻。并发拨号（IPv4 / IPv6 同时试）时回调来自不同 goroutine，读写都加锁
type traceMarks struct {
	mu sync.Mutex
	v  marks
}

func (m *traceMarks) set(f func(v *marks)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f(&m.v)
}

// snapshot 请求结束后取一份
func (m *traceMarks) snapshot() marks {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.v
}

func (m *traceMarks) trace() *httptrace.ClientTrace {
	stamp := func(field func(v *marks) *time.Time) {
		m.set(func(v *marks) { *field(v) = time.Now() })
	}
	return &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) { stamp(func(v *marks) *time.Time { return &v.dnsStart }) },
		DNSDone:  func(httptrace.DNSDoneInfo) { stamp(func(v *marks) *time.Time { return &v.dnsDone }) },
		ConnectStart: func(string, string) {
			m.set(func(v *marks) {
				if v.connectStart.IsZero() {
					v.connectStart = time.Now() // 多个地址轮流试时，从第一次开始算
				}
			})
		},
		ConnectDone: func(_, _ string, err error) {
			if err == nil {
				stamp(func(v *marks) *time.Time { return &v.connectDone })
			}
		},
		TLSHandshakeStart: func() { stamp(func(v *marks) *time.Time { return &v.tlsStart }) },
		TLSHandshakeDone: func(cs tls.ConnectionState, err error) {
			m.set(func(v *marks) {
				if err == nil {
					v.tlsDone = time.Now()
				}
				if len(cs.PeerCertificates) > 0 {
					v.certNotAfter = cs.PeerCertificates[0].NotAfter
				}
				// 校验不过时握手状态里没有证书：从错误里取这次对方出示的那张（否则库里取到的是以前那张校验过的）
				var verifyErr *tls.CertificateVerificationError
				if errors.As(err, &verifyErr) && len(verifyErr.UnverifiedCertificates) > 0 {
					v.certNotAfter = verifyErr.UnverifiedCertificates[0].NotAfter
				}
			})
		},
		WroteRequest:         func(httptrace.WroteRequestInfo) { stamp(func(v *marks) *time.Time { return &v.wrote }) },
		GotFirstResponseByte: func() { stamp(func(v *marks) *time.Time { return &v.firstByte }) },
	}
}

func ms(from, to time.Time) float64 {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return 0
	}
	return float64(to.Sub(from).Microseconds()) / 1000
}

// Probe 见 Prober。地址用 url.URL 组装（G10），host 与 path 已由目标合成那一步校验过
func (p *httpProber) Probe(ctx context.Context, scheme, host, path string) Result {
	res := Result{Host: host, Scheme: scheme, Path: path, At: p.now()}
	// 路径里可能带查询串：先按地址解析，再把路径与查询分别放进 url.URL（直接放进 Path 会把 ? 转义成 %3F）
	ref, err := url.Parse(path)
	if err != nil || ref.Scheme != "" || ref.Host != "" {
		res.ErrorType = probe.ErrorOther
		return res
	}
	target := url.URL{Scheme: scheme, Host: host, Path: ref.Path, RawQuery: ref.RawQuery}
	tm := &traceMarks{}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, tm.trace()), http.MethodGet, target.String(), nil)
	if err != nil {
		res.ErrorType = probe.ErrorOther
		return res
	}
	req.Header.Set("User-Agent", p.userAgent)

	start := time.Now()
	resp, err := p.client.Do(req)
	if err == nil {
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyRead))
		resp.Body.Close()
		res.StatusCode = resp.StatusCode
		res.Server, res.ContentType = serverHeader(resp.Header), mediaType(resp.Header)
		if to, lerr := resp.Location(); lerr == nil && resp.StatusCode/100 == 3 {
			res.RedirectsToHTTPS = to.Scheme == probe.SchemeHTTPS && strings.EqualFold(to.Hostname(), target.Hostname())
		}
		if err != nil && !errors.Is(err, io.EOF) {
			res.StatusCode = 0 // 回应头收到了但体没读完：按没打开算
		} else {
			err = nil
		}
	}
	end := time.Now()

	m := tm.snapshot()
	res.Phases = probe.Phases{
		DNS:     ms(m.dnsStart, m.dnsDone),
		Connect: ms(m.connectStart, m.connectDone),
		TLS:     ms(m.tlsStart, m.tlsDone),
		TTFB:    ms(m.wrote, m.firstByte),
	}
	res.TotalMs = ms(start, end)
	res.CertNotAfter, res.Secured = m.certNotAfter, !m.tlsDone.IsZero()
	if err != nil {
		res.ErrorType = classify(err, m)
	}
	return res
}

// classify 失败的类别：先按 Go 的错误类型，认不出时按走到了哪一段（⛔ 不比较错误文字，G1）
func classify(err error, m marks) string {
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var unknownAuth x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var invalid x509.CertificateInvalidError
	var alert tls.AlertError
	var record tls.RecordHeaderError
	var netErr net.Error
	var opErr *net.OpError
	switch {
	case errors.As(err, &dnsErr):
		return probe.ErrorDNS
	// 只差证书校验的三种，各写清是哪一种
	case errors.As(err, &hostErr):
		return probe.ErrorCertName
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return probe.ErrorCertExpired
	case errors.As(err, &unknownAuth):
		return probe.ErrorCertUntrusted
	case errors.As(err, &certErr), errors.As(err, &invalid), errors.As(err, &alert), errors.As(err, &record):
		return probe.ErrorTLS
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return probe.ErrorTimeout
	case errors.As(err, &opErr) && opErr.Op == "dial":
		return probe.ErrorConnect
	}
	switch {
	case !m.dnsStart.IsZero() && m.dnsDone.IsZero():
		return probe.ErrorDNS
	case !m.connectStart.IsZero() && m.connectDone.IsZero():
		return probe.ErrorConnect
	case !m.tlsStart.IsZero() && m.tlsDone.IsZero():
		return probe.ErrorTLS
	}
	return probe.ErrorOther
}

// serverHeader 回应头 Server：去掉控制字符，截到 maxHeaderValue 字节
func serverHeader(h http.Header) string {
	return clip(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(h.Get("Server"))))
}

// mediaType 回应的内容类型只取媒体类型（小写，不含参数）；格式不对时取分号前那一段
func mediaType(h http.Header) string {
	raw := strings.TrimSpace(h.Get("Content-Type"))
	if raw == "" {
		return ""
	}
	mt, _, err := mime.ParseMediaType(raw)
	if err != nil {
		mt, _, _ = strings.Cut(raw, ";")
	}
	return clip(strings.ToLower(strings.TrimSpace(mt)))
}

// clip 截到最多 maxHeaderValue 字节，不切断一个字
func clip(s string) string {
	if len(s) <= maxHeaderValue {
		return s
	}
	end := maxHeaderValue
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}
