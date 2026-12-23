package probe

import (
	"context"
	"sync"
	"time"

	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// 用 https 还是 http 打开一个入口。
//
// 路由资源里有 TLS（或分不清）的一律 https。看不到 TLS 的，不能直接改打 http：TLS 常常在路由之外终止（云负载均衡、CDN、
// 用注解配的证书），那时 80 端口多半只回一个跳转，改打 http 就看不见证书快到期、也看不见 https 断了。
// 所以先照旧打 https，只有「从来没用 https 打开过、https 连握手都没成功、而 http 有回应」才算它是只开 80 端口的入口

const (
	// httpsHistorySince 往回看多久「用 https 打开过」；与主控看「以前打开成功过」同一个长度
	httpsHistorySince = command.MaxProbeSince
	// recheckHTTPSEvery 按 http 打的入口隔多久再试一次 https（后来在外面加上了 TLS 的，改回 https）
	recheckHTTPSEvery = time.Hour
)

// HTTPSHistory 以前用 https 收到过回应的域名（repository.ProbeQueryRepository 满足）
type HTTPSHistory interface {
	OpenedOverHTTPS(ctx context.Context, clusterID string, since time.Duration) ([]string, error)
}

// openingMemory 记着看不到 TLS 的那些入口该怎么打；只在内存里，重启后从历史里读回用 https 打开过的
type openingMemory struct {
	mu          sync.Mutex
	historyRead bool
	https       map[string]bool      // 用 https 打开过：从此只打 https
	httpUntil   map[string]time.Time // 确认只有 http 的：到这一刻为止直接打 http
}

func newOpeningMemory(historyRead bool) *openingMemory {
	return &openingMemory{historyRead: historyRead, https: map[string]bool{}, httpUntil: map[string]time.Time{}}
}

func (m *openingMemory) read() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.historyRead
}

func (m *openingMemory) markRead() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.historyRead = true
}

func (m *openingMemory) markHTTPS(hosts ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, h := range hosts {
		m.https[h] = true
		delete(m.httpUntil, h)
	}
}

func (m *openingMemory) markHTTP(host string, until time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.httpUntil[host] = until
}

// known 这个入口已经知道该用哪种方式打；空串 = 不知道
func (m *openingMemory) known(host string, now time.Time) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.https[host]:
		return probe.SchemeHTTPS
	case now.Before(m.httpUntil[host]):
		return probe.SchemeHTTP
	}
	return ""
}

// readHistory 有看不到 TLS 的入口时，读一次以前用 https 打开过哪些；没读到就下一次刷新再读
func (s *probeService) readHistory(ctx context.Context, hosts map[string]bool) {
	needed := false
	for _, noTLS := range hosts {
		needed = needed || noTLS
	}
	if !needed || s.opening.read() {
		return
	}
	opened, err := s.history.OpenedOverHTTPS(ctx, s.clusterID, httpsHistorySince)
	if err != nil {
		log.Warn("读以前用 https 打开过哪些入口失败，只开 80 端口的入口先不下结论", "err", err)
		return
	}
	s.opening.markHTTPS(opened...)
	s.opening.markRead()
}

// open 打开一个入口；这一次下不了结论时结果是空的（没有域名）
func (s *probeService) open(ctx context.Context, t target, now time.Time) Result {
	https := func() Result { return s.prober.Probe(ctx, probe.SchemeHTTPS, t.Host, t.Path) }
	if !t.NoTLS {
		return https()
	}
	switch s.opening.known(t.Host, now) {
	case probe.SchemeHTTPS:
		return https()
	case probe.SchemeHTTP:
		if r := s.prober.Probe(ctx, probe.SchemeHTTP, t.Host, t.Path); !r.RedirectsToHTTPS {
			return r
		}
	}
	secure := https()
	if secure.Secured {
		s.opening.markHTTPS(t.Host)
		return secure
	}
	if secure.ErrorType == probe.ErrorDNS || secure.ErrorType == probe.ErrorOther { // 换成 http 也一样
		return secure
	}
	plain := s.prober.Probe(ctx, probe.SchemeHTTP, t.Host, t.Path)
	switch {
	case plain.StatusCode == 0, plain.RedirectsToHTTPS:
		return secure
	case !s.opening.read(): // 不知道以前有没有 https：说它断了、说它本来就只有 http，都可能错
		return Result{}
	}
	s.opening.markHTTP(t.Host, now.Add(recheckHTTPSEvery))
	return plain
}
