package platform

import (
	"context"
	"errors"
	"net"
	"syscall"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// fakeNet 假的往外连：每次调用按 took 推时钟、返回给定的结果
type fakeNet struct {
	clock  *time.Time
	livez  map[string]answer // exclude → 回应
	dial   error
	lookup func() (int, error)
	asked  []string
}

type answer struct {
	status int
	took   time.Duration
	err    error
}

func (f *fakeNet) DialTCP(context.Context, string) error { return f.dial }
func (f *fakeNet) DialTLS(_ context.Context, address string) error {
	f.asked = append(f.asked, address)
	return f.dial
}
func (f *fakeNet) GetAPIServer(_ context.Context, _, path, exclude string) (int, error) {
	f.asked = append(f.asked, path+"!"+exclude)
	a := f.livez[exclude]
	*f.clock = f.clock.Add(a.took)
	return a.status, a.err
}
func (f *fakeNet) LookupHost(context.Context, string, string) (int, error) { return f.lookup() }

func newFake(f *fakeNet) *probes {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f.clock = &at
	return &probes{net: f, now: func() time.Time { return *f.clock }}
}

// etcd 正不正常从「整份」与「跳过 etcd 的那份」比出来；没权限、别的检查没过都不算 etcd 坏了
func TestCheckEtcd(t *testing.T) {
	const ms = time.Millisecond
	for name, c := range map[string]struct {
		whole, rest answer
		ok          bool
		latency     float64
		errType     string
		asks        int
	}{
		"正常，只问一次":          {whole: answer{status: 200, took: 8 * ms}, ok: true, latency: 8, asks: 1},
		"etcd 没过":          {whole: answer{status: 500, took: 2005 * ms}, rest: answer{status: 200, took: 5 * ms}, latency: 2000, errType: cluster.EndpointErrorBadAnswer, asks: 2},
		"etcd 慢但没断":        {whole: answer{status: 200, took: 1500 * ms}, rest: answer{status: 200, took: 10 * ms}, ok: true, latency: 1490, asks: 2},
		"卡在 etcd 上":        {whole: answer{err: context.DeadlineExceeded, took: 4000 * ms}, rest: answer{status: 200, took: 5 * ms}, latency: 3995, errType: cluster.EndpointErrorBadAnswer, asks: 2},
		"慢的是别的检查":          {whole: answer{status: 200, took: 1500 * ms}, rest: answer{status: 200, took: 1490 * ms}, ok: true, latency: 10, asks: 2},
		"别的检查没过":           {whole: answer{status: 500, took: 5 * ms}, rest: answer{status: 500, took: 5 * ms}, latency: 5, errType: cluster.EndpointErrorUnhealthy, asks: 2},
		"没有权限":             {whole: answer{status: 403, took: 5 * ms}, latency: 5, errType: cluster.EndpointErrorForbidden, asks: 1},
		"没有这条路径":           {whole: answer{status: 404, took: 5 * ms}, latency: 5, errType: cluster.EndpointErrorForbidden, asks: 1},
		"端口没人听，不再问第二次":     {whole: answer{err: syscall.ECONNREFUSED}, errType: cluster.EndpointErrorRefused, asks: 1},
		"整个 API server 卡住": {whole: answer{err: context.DeadlineExceeded, took: 4000 * ms}, rest: answer{err: context.DeadlineExceeded, took: 4000 * ms}, latency: 4000, errType: cluster.EndpointErrorTimeout, asks: 2},
	} {
		f := &fakeNet{livez: map[string]answer{"": c.whole, "etcd": c.rest}}
		got := newFake(f).CheckEtcd(context.Background(), "10.0.0.1:6443")
		if got.OK != c.ok || got.LatencyMs != c.latency || got.ErrorType != c.errType || len(f.asked) != c.asks {
			t.Errorf("%s：得到 %+v，问了 %v", name, got, f.asked)
		}
	}
}

// 没成的原因按错误的类型分
func TestErrorType(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"成了":          {nil, ""},
		"等到时限":        {context.DeadlineExceeded, cluster.EndpointErrorTimeout},
		"连接超时":        {&net.OpError{Op: "dial", Err: syscall.ETIMEDOUT}, cluster.EndpointErrorTimeout},
		"拒绝":          {&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, cluster.EndpointErrorRefused},
		"没有路由":        {&net.OpError{Op: "dial", Err: syscall.EHOSTUNREACH}, cluster.EndpointErrorUnreachable},
		"DNS 没答":      {&net.DNSError{IsTimeout: true}, cluster.EndpointErrorTimeout},
		"DNS 说没有这个名字": {&net.DNSError{IsNotFound: true}, cluster.EndpointErrorBadAnswer},
		"别的":          {errors.New("x"), cluster.EndpointErrorOther},
	} {
		if got := errorType(c.err); got != c.want {
			t.Errorf("%s：%q，应为 %q", name, got, c.want)
		}
	}
}

// 名字答了但没有地址，按答得不对算
func TestResolveName_NoAddress(t *testing.T) {
	p := newFake(&fakeNet{lookup: func() (int, error) { return 0, nil }})
	if got := p.ResolveName(context.Background(), "10.0.0.2:53", "kubernetes.default.svc.cluster.local."); got.OK || got.ErrorType != cluster.EndpointErrorBadAnswer {
		t.Errorf("得到 %+v", got)
	}
}
