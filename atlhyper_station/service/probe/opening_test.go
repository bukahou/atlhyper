package probe

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/probe"
)

const shop = "shop.example.com"

// scriptedProber 按方式给结果；calls 是依次用了哪种方式
type scriptedProber struct {
	https, http Result
	calls       []string
}

func (p *scriptedProber) Probe(_ context.Context, scheme, host, path string) Result {
	p.calls = append(p.calls, scheme)
	r := p.https
	if scheme == probe.SchemeHTTP {
		r = p.http
	}
	r.Host, r.Scheme, r.Path = host, scheme, path
	return r
}

type fakeHistory struct {
	hosts []string
	err   error
	reads int
}

func (h *fakeHistory) OpenedOverHTTPS(context.Context, string, time.Duration) ([]string, error) {
	h.reads++
	return h.hosts, h.err
}

var (
	refused     = Result{ErrorType: probe.ErrorConnect}
	fakeCert    = Result{ErrorType: probe.ErrorTLS, CertNotAfter: time.Date(2036, 1, 1, 0, 0, 0, 0, time.UTC)} // 入口控制器自己签的默认证书
	unresolved  = Result{ErrorType: probe.ErrorDNS}
	opened      = Result{StatusCode: 200}
	openedHTTPS = Result{StatusCode: 200, Secured: true}
	slowHTTPS   = Result{ErrorType: probe.ErrorTimeout, Secured: true} // 握手成功了，应用没回
	toHTTPS     = Result{StatusCode: 301, RedirectsToHTTPS: true}
)

type openingRig struct {
	*probeService
	prober  *scriptedProber
	history *fakeHistory
	emitter *fakeEmitter
	now     time.Time
}

func newOpeningRig(noTLS bool, prober *scriptedProber, history *fakeHistory) *openingRig {
	r := &openingRig{prober: prober, history: history, emitter: &fakeEmitter{}, now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	r.probeService = NewProbeService(Deps{ClusterID: "c1", Hosts: &fakeHosts{hosts: map[string]bool{shop: noTLS}}, Config: &fakeConfig{},
		Prober: prober, Emitter: r.emitter, History: history}).(*probeService)
	r.RefreshTargets(context.Background())
	return r
}

// round 打一轮，返回发出去的那条（没发为 nil）与这一轮用了哪几种方式
func (r *openingRig) round() (*Result, string) {
	r.now = r.now.Add(30 * time.Second)
	r.prober.calls = nil
	sent := len(r.emitter.rounds)
	r.ProbeDue(context.Background(), r.now)
	calls := strings.Join(r.prober.calls, " ")
	if len(r.emitter.rounds) == sent {
		return nil, calls
	}
	return &r.emitter.rounds[sent][0], calls
}

// 每种入口第一次打的时候用哪种方式、发出去的是哪一条
func TestOpen_WhichScheme(t *testing.T) {
	for _, c := range []struct {
		name        string
		noTLS       bool
		https, http Result
		history     []string
		calls       string
		scheme      string
		errorType   string
	}{
		{"路由里有 TLS，https 断了：只打 https", false, refused, opened, nil, "https", "https", probe.ErrorConnect},
		{"看不到 TLS，443 没开", true, refused, opened, nil, "https http", "http", ""},
		{"看不到 TLS，443 是默认证书", true, fakeCert, opened, nil, "https http", "http", ""},
		{"看不到 TLS，但外面终止了 TLS", true, openedHTTPS, toHTTPS, nil, "https", "https", ""},
		{"外面终止了 TLS、现在断了，80 只跳转", true, refused, toHTTPS, nil, "https http", "https", probe.ErrorConnect},
		{"以前用 https 打开过、现在断了，80 有回应", true, refused, opened, []string{shop}, "https", "https", probe.ErrorConnect},
		{"握手成功、应用没回", true, slowHTTPS, opened, nil, "https", "https", probe.ErrorTimeout},
		{"两种都没有回应", true, refused, refused, nil, "https http", "https", probe.ErrorConnect},
		{"域名解析不出来", true, unresolved, opened, nil, "https", "https", probe.ErrorDNS},
	} {
		r := newOpeningRig(c.noTLS, &scriptedProber{https: c.https, http: c.http}, &fakeHistory{hosts: c.history})
		got, calls := r.round()
		if got == nil || calls != c.calls || got.Scheme != c.scheme || got.ErrorType != c.errorType {
			t.Errorf("%s：打了 %q，发出 %+v", c.name, calls, got)
		}
	}
}

// 确认只有 http 的，之后直接打 http：没有回应照样报；隔一小时再试一次 https，通了就改回 https
func TestOpen_PlainHTTPRemembered(t *testing.T) {
	p := &scriptedProber{https: refused, http: opened}
	r := newOpeningRig(true, p, &fakeHistory{})
	r.round()
	if got, calls := r.round(); calls != "http" || got.StatusCode != 200 {
		t.Fatalf("第二次起直接打 http：%q %+v", calls, got)
	}
	p.http = refused
	if got, calls := r.round(); calls != "http" || got.Scheme != probe.SchemeHTTP || got.ErrorType != probe.ErrorConnect {
		t.Fatalf("http 没有回应照样发：%q %+v", calls, got)
	}
	p.http, p.https = opened, openedHTTPS
	r.now = r.now.Add(time.Hour)
	if got, calls := r.round(); calls != "https" || got.Scheme != probe.SchemeHTTPS {
		t.Fatalf("隔一小时再试 https：%q %+v", calls, got)
	}
	p.https = refused
	if got, calls := r.round(); calls != "https" || got.ErrorType != probe.ErrorConnect {
		t.Fatalf("用 https 打开过之后只打 https：%q %+v", calls, got)
	}
}

// 按 http 打着的入口开始往 https 跳：说明外面有 TLS 了，当场改打 https
func TestOpen_RedirectEndsPlainHTTP(t *testing.T) {
	p := &scriptedProber{https: refused, http: opened}
	r := newOpeningRig(true, p, &fakeHistory{})
	r.round()
	p.http, p.https = toHTTPS, openedHTTPS
	if got, calls := r.round(); calls != "http https" || got.Scheme != probe.SchemeHTTPS || got.StatusCode != 200 {
		t.Fatalf("当场改打 https：%q %+v", calls, got)
	}
}

// 历史还没读到时（刚装好，ClickHouse 比 Agent 晚起来），不知道以前有没有 https：http 有回应的先不发，别的照发；读到了才算
func TestOpen_HistoryNotReadYet(t *testing.T) {
	p := &scriptedProber{https: refused, http: opened}
	h := &fakeHistory{err: errors.New("connection refused")}
	r := newOpeningRig(true, p, h)
	if got, calls := r.round(); got != nil || calls != "https http" {
		t.Fatalf("先不下结论：%q %+v", calls, got)
	}
	p.http = refused
	if got, _ := r.round(); got == nil || got.ErrorType != probe.ErrorConnect {
		t.Fatalf("两种都没有回应的照发：%+v", got)
	}
	p.http, h.err = opened, nil
	r.RefreshTargets(context.Background())
	if got, _ := r.round(); got == nil || got.Scheme != probe.SchemeHTTP {
		t.Fatalf("读到历史后按 http 发：%+v", got)
	}
	reads := h.reads
	r.RefreshTargets(context.Background())
	if h.reads != reads {
		t.Error("读到一次就不再读")
	}
}

// 没有看不到 TLS 的入口时不用查历史
func TestOpen_HistoryOnlyWhenNeeded(t *testing.T) {
	h := &fakeHistory{}
	newOpeningRig(false, &scriptedProber{https: openedHTTPS}, h)
	if h.reads != 0 {
		t.Errorf("查了 %d 次", h.reads)
	}
}
