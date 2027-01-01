package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/probe"
)

func trusting(srv *httptest.Server) *tls.Config {
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	return &tls.Config{RootCAs: pool}
}

func hostOf(t *testing.T, srv *httptest.Server) string {
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host
}

func TestProbe_OK(t *testing.T) {
	var gotUA, gotPath string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotPath = r.Header.Get("User-Agent"), r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	p := newHTTPProber(5*time.Second, trusting(srv))
	r := p.Probe(context.Background(), probe.SchemeHTTPS, hostOf(t, srv), "/healthz")
	if r.ErrorType != "" || r.StatusCode != http.StatusNoContent {
		t.Fatalf("应打开：%+v", r)
	}
	if !strings.HasPrefix(gotUA, "AtlHyper-Probe/") || gotPath != "/healthz" {
		t.Errorf("请求头与路径：%q %q", gotUA, gotPath)
	}
	if r.CertNotAfter.IsZero() || r.Phases.TLS <= 0 || r.TotalMs <= 0 || r.Phases.Connect <= 0 {
		t.Errorf("耗时与证书：%+v", r)
	}
}

func TestProbe_DoesNotFollowRedirect(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://elsewhere.example.com/", http.StatusFound)
	}))
	defer srv.Close()
	r := newHTTPProber(5*time.Second, trusting(srv)).Probe(context.Background(), probe.SchemeHTTPS, hostOf(t, srv), "/")
	if r.StatusCode != http.StatusFound || r.ErrorType != "" {
		t.Errorf("3xx 本身就是结果：%+v", r)
	}
}

func TestProbe_UntrustedCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	r := newHTTPProber(5*time.Second, nil).Probe(context.Background(), probe.SchemeHTTPS, hostOf(t, srv), "/")
	if r.ErrorType != probe.ErrorCertUntrusted || r.StatusCode != 0 {
		t.Errorf("证书不受信：%+v", r)
	}
	// 换上校验不过的证书时，记的是这次对方出示的证书（不记它，库里取到的就是以前那张校验过的）
	if want := srv.Certificate().NotAfter; !r.CertNotAfter.Equal(want) {
		t.Errorf("校验不过也要记下对方出示的证书到期时间：%v，应为 %v", r.CertNotAfter, want)
	}
}

func TestProbe_ConnectionRefused(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	r := newHTTPProber(3*time.Second, nil).Probe(context.Background(), probe.SchemeHTTPS, addr, "/")
	if r.ErrorType != probe.ErrorConnect {
		t.Errorf("连不上：%+v", r)
	}
}

func TestClassify(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		err  error
		m    marks
		want string
	}{
		{"域名解析", &url.Error{Err: &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", IsNotFound: true}}}, marks{}, probe.ErrorDNS},
		{"证书不受信任", &url.Error{Err: &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}}, marks{}, probe.ErrorCertUntrusted},
		{"证书过期", &url.Error{Err: &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Reason: x509.Expired}}}, marks{}, probe.ErrorCertExpired},
		{"证书与域名对不上", &url.Error{Err: &tls.CertificateVerificationError{Err: x509.HostnameError{}}}, marks{}, probe.ErrorCertName},
		{"证书别的不合格", &url.Error{Err: &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Reason: x509.NotAuthorizedToSign}}}, marks{}, probe.ErrorTLS},
		{"超时", context.DeadlineExceeded, marks{}, probe.ErrorTimeout},
		{"拨号", &net.OpError{Op: "dial", Err: errors.New("refused")}, marks{}, probe.ErrorConnect},
		{"认不出类型时按走到哪一段：握手没完成", errors.New("eof"), marks{tlsStart: now}, probe.ErrorTLS},
		{"认不出", errors.New("eof"), marks{}, probe.ErrorOther},
	}
	for _, c := range cases {
		if got := classify(c.err, c.m); got != c.want {
			t.Errorf("%s：%s，期望 %s", c.name, got, c.want)
		}
	}
}

// 探测路径带查询串：? 后面是查询，不能被转义成 %3F 当成路径的一部分
func TestProbe_PathWithQuery(t *testing.T) {
	var gotPath, gotQuery string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	r := newHTTPProber(5*time.Second, trusting(srv)).Probe(context.Background(), probe.SchemeHTTPS, hostOf(t, srv), "/health?full=1")
	if r.ErrorType != "" || gotPath != "/health" || gotQuery != "full=1" {
		t.Errorf("路径 %q 查询 %q：%+v", gotPath, gotQuery, r)
	}
}

// http 的入口打 http，没有证书；往 https 跳的认得出来。https 握手成功的带标记
func TestProbe_Scheme(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, "https://127.0.0.1/", http.StatusMovedPermanently)
		case "/login":
			http.Redirect(w, r, "https://sso.example.com/", http.StatusFound)
		}
	}))
	defer plain.Close()
	p := newHTTPProber(5*time.Second, nil)
	r := p.Probe(context.Background(), probe.SchemeHTTP, hostOf(t, plain), "/")
	if r.StatusCode != http.StatusOK || r.Scheme != probe.SchemeHTTP || r.Secured || r.RedirectsToHTTPS || !r.CertNotAfter.IsZero() || r.Phases.TLS != 0 {
		t.Errorf("http 打得开、没有证书：%+v", r)
	}
	if r := p.Probe(context.Background(), probe.SchemeHTTP, hostOf(t, plain), "/moved"); !r.RedirectsToHTTPS {
		t.Errorf("往 https 跳：%+v", r)
	}
	if r := p.Probe(context.Background(), probe.SchemeHTTP, hostOf(t, plain), "/login"); r.RedirectsToHTTPS || r.StatusCode != http.StatusFound {
		t.Errorf("跳到别的域名的登录页：%+v", r)
	}
	if r := p.Probe(context.Background(), probe.SchemeHTTPS, hostOf(t, plain), "/"); r.Secured || r.ErrorType != probe.ErrorTLS {
		t.Errorf("443 上不是 TLS：%+v", r)
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	if r := newHTTPProber(5*time.Second, trusting(srv)).Probe(context.Background(), probe.SchemeHTTPS, hostOf(t, srv), "/"); !r.Secured {
		t.Errorf("握手成功：%+v", r)
	}
	if r := p.Probe(context.Background(), probe.SchemeHTTPS, hostOf(t, srv), "/"); r.Secured {
		t.Errorf("证书校验不过不算有能用的 https：%+v", r)
	}
}
