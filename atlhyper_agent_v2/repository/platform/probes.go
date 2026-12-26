// Package platform repository.PlatformProbeRepository 的实现：试一次、分清为什么没成
package platform

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"syscall"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/cluster"
)

const (
	// kubeletPort kubelet 的端口（TLS）
	kubeletPort = "10250"
	// livezPath API server 自己的健康检查（登录过的账号都能读），里面有一项是问 etcd；
	// 单独那一项的路径（/livez/etcd）要另给权限，这里用「整份」与「跳过 etcd 的那份」比出来
	livezPath = "/livez"
	etcdCheck = "etcd"
	// compareAboveMs 整份慢过这么多毫秒时，再问一次跳过 etcd 的那份，把别的检查占的时间扣掉
	compareAboveMs = 300
)

type probes struct {
	net sdk.NetClient
	now func() time.Time
}

// NewProbeRepository 创建
func NewProbeRepository(client sdk.NetClient) repository.PlatformProbeRepository {
	return &probes{net: client, now: time.Now}
}

func (p *probes) ConnectPod(ctx context.Context, address string) repository.Attempt {
	return p.timed(ctx, repository.PlatformConnectTimeout, func(ctx context.Context) error { return p.net.DialTCP(ctx, address) })
}

func (p *probes) ConnectKubelet(ctx context.Context, nodeIP string) repository.Attempt {
	return p.timed(ctx, repository.PlatformConnectTimeout, func(ctx context.Context) error {
		return p.net.DialTLS(ctx, net.JoinHostPort(nodeIP, kubeletPort))
	})
}

func (p *probes) ResolveName(ctx context.Context, server, name string) repository.Attempt {
	answers := 0
	got := p.timed(ctx, repository.PlatformConnectTimeout, func(ctx context.Context) (err error) {
		answers, err = p.net.LookupHost(ctx, server, name)
		return err
	})
	if got.OK && answers == 0 {
		got.OK, got.ErrorType = false, cluster.EndpointErrorBadAnswer
	}
	return got
}

// CheckEtcd 先问整份 /livez：过了就是 etcd 也过了。没过或答得慢时再问跳过 etcd 的那份：
// 那份过了 = 坏在 etcd；慢的时间也只算 etcd 占的那一段
func (p *probes) CheckEtcd(ctx context.Context, apiServer string) repository.Attempt {
	whole := p.livez(ctx, apiServer, "")
	if whole.ErrorType == cluster.EndpointErrorForbidden || (whole.OK && whole.LatencyMs < compareAboveMs) {
		return whole
	}
	if !whole.OK && whole.ErrorType != cluster.EndpointErrorBadAnswer && whole.ErrorType != cluster.EndpointErrorTimeout {
		return whole // 连都没连上：再问一次也一样
	}
	rest := p.livez(ctx, apiServer, etcdCheck)
	switch {
	case rest.OK:
		whole.LatencyMs = max(0, whole.LatencyMs-rest.LatencyMs)
		if !whole.OK { // 整份等到时限也没答，跳过 etcd 的那份马上就答：卡在 etcd
			whole.ErrorType = cluster.EndpointErrorBadAnswer
		}
	case whole.ErrorType == cluster.EndpointErrorBadAnswer:
		whole.ErrorType = cluster.EndpointErrorUnhealthy // 不算 etcd 也没过：API server 自己的别的检查没过
	}
	return whole
}

func (p *probes) livez(ctx context.Context, apiServer, exclude string) repository.Attempt {
	status := 0
	got := p.timed(ctx, repository.PlatformAnswerTimeout, func(ctx context.Context) (err error) {
		status, err = p.net.GetAPIServer(ctx, apiServer, livezPath, exclude)
		return err
	})
	if !got.OK || status == http.StatusOK {
		return got
	}
	got.OK = false
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		got.ErrorType = cluster.EndpointErrorForbidden
	case http.StatusInternalServerError, http.StatusServiceUnavailable:
		got.ErrorType = cluster.EndpointErrorBadAnswer
	default:
		got.ErrorType = cluster.EndpointErrorOther
	}
	return got
}

// timed 在时限内试一次，记下用了多久、没成是为什么
func (p *probes) timed(ctx context.Context, limit time.Duration, try func(ctx context.Context) error) repository.Attempt {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	begin := p.now()
	err := try(ctx)
	took := float64(p.now().Sub(begin).Microseconds()) / 1000
	return repository.Attempt{OK: err == nil, LatencyMs: took, ErrorType: errorType(err)}
}

// errorType 没成的原因：按错误的类型分，不看文字
func errorType(err error) string {
	var dnsErr *net.DNSError
	var netErr net.Error
	switch {
	case err == nil:
		return ""
	case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		return cluster.EndpointErrorBadAnswer
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.As(err, &dnsErr) && dnsErr.IsTimeout, errors.As(err, &netErr) && netErr.Timeout():
		return cluster.EndpointErrorTimeout
	case errors.Is(err, syscall.ECONNREFUSED):
		return cluster.EndpointErrorRefused
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return cluster.EndpointErrorUnreachable
	}
	return cluster.EndpointErrorOther
}
