// Package intakelimit 采集器的部件 intake_limit：几个接收口合起来，同一刻最多收几个请求，多的回「稍后再送」。
//
// 收应用数据的口与机器自己的指标在同一个进程里。应用一下子送来很多时，请求的正文与解开之后的样子都在内存里，
// 采集器自带的内存上限（memory_limiter）隔一会儿才看一次、而且是解开之后才看，挡不住：要在读正文之前就不收。
// 官方另有一个同名的扩展也是在口上看内存，但 gRPC 的仍是解开之后才看，回的又是 RESOURCE_EXHAUSTED，客户端不当成可以再送。
package intakelimit

import (
	"context"
	"errors"
	"net/http"
	"runtime/metrics"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/extension/extensionmiddleware"
	"golang.org/x/sync/semaphore"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/tap"
)

var extensionType = component.MustNewType("intake_limit")

// Config 由 atlhyper_agent/machineconfig 与 atlhyper_station/collectorconfig 生成
type Config struct {
	MaxRequests int `mapstructure:"max_requests"`
	// MiBPerPlace HTTP 的一个请求每这么大占一份，最大的把几份全占了；不写就每个请求一份。gRPC 的不知道多大，都是一份
	MiBPerPlace int `mapstructure:"mib_per_place"`
	// RefuseAboveMiB 程序的内存（Go 的堆）用到这么多就先不收；不写就不看
	RefuseAboveMiB int `mapstructure:"refuse_above_mib"`
}

func (c *Config) Validate() error {
	if c.MaxRequests < 1 {
		return errors.New("max_requests 要大于 0")
	}
	if c.MiBPerPlace < 0 || c.RefuseAboveMiB < 0 {
		return errors.New("mib_per_place 与 refuse_above_mib 不能是负的")
	}
	return nil
}

// NewFactory 部件 intake_limit
func NewFactory() extension.Factory {
	return extension.NewFactory(extensionType, func() component.Config { return &Config{} },
		func(_ context.Context, _ extension.Settings, cfg component.Config) (extension.Extension, error) {
			c := cfg.(*Config)
			return &limit{Config: *c, places: semaphore.NewWeighted(int64(c.MaxRequests)), heap: heapInUse}, nil
		}, component.StabilityLevelStable)
}

const (
	// waitForPlace HTTP 的满了时等多久：等着的没有读正文，不占内存
	waitForPlace = 3 * time.Second
	// holdAtMost 一个请求最多占着多久：正文送到一半不动了的，不能一直占着
	holdAtMost = 10 * time.Second
)

type limit struct {
	component.StartFunc
	component.ShutdownFunc
	Config
	places *semaphore.Weighted
	heap   func() uint64
}

var (
	_ extensionmiddleware.HTTPServer = (*limit)(nil)
	_ extensionmiddleware.GRPCServer = (*limit)(nil)
)

// tooMuch 内存用到线了：再收下去，解开的、排着队的都在内存里。让出来由 memory_limiter 催着回收
func (l *limit) tooMuch() bool {
	return l.RefuseAboveMiB > 0 && l.heap() > uint64(l.RefuseAboveMiB)<<20
}

const heapObjects = "/memory/classes/heap/objects:bytes"

// heapInUse 与 memory_limiter 量的是同一个数（还没有回收的也算），这样读不用停下整个程序
func heapInUse() uint64 {
	sample := []metrics.Sample{{Name: heapObjects}}
	metrics.Read(sample)
	return sample[0].Value.Uint64()
}

// commonRatio 压缩过的请求按解开之后是几倍算。链路、日志里重复的多，十几倍是常有的
const commonRatio = 20

// placesFor 这个请求占几份
func (l *limit) placesFor(r *http.Request) int64 {
	if l.MiBPerPlace == 0 {
		return 1
	}
	size := r.ContentLength
	if size < 0 { // 没有说多大
		return int64(l.MaxRequests)
	}
	if encoding := r.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		size *= commonRatio
	}
	return min(1+size/(int64(l.MiBPerPlace)<<20), int64(l.MaxRequests))
}

const notNow = "too much at once, send it again a little later"

// GetHTTPHandler 满了时等一会儿，还是满的回 503：OTLP 的客户端会隔一会儿再送
func (l *limit) GetHTTPHandler(context.Context) (extensionmiddleware.WrapHTTPHandlerFunc, error) {
	return func(_ context.Context, next http.Handler) (http.Handler, error) {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			places := l.placesFor(r)
			waiting, cancel := context.WithTimeout(r.Context(), waitForPlace)
			defer cancel()
			if l.tooMuch() || l.places.Acquire(waiting, places) != nil {
				if r.Context().Err() != nil {
					return // 对方不等了
				}
				w.Header().Set("Retry-After", "1")
				http.Error(w, notNow, http.StatusServiceUnavailable)
				return
			}
			defer l.places.Release(places)
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(holdAtMost))
			next.ServeHTTP(w, r)
		}), nil
	}, nil
}

// GetGRPCServerOptions 在读正文之前看：满了当场回 UNAVAILABLE，客户端同样会再送。这里不能等，等的是整条连接
func (l *limit) GetGRPCServerOptions(context.Context) ([]grpc.ServerOption, error) {
	return []grpc.ServerOption{grpc.InTapHandle(func(ctx context.Context, _ *tap.Info) (context.Context, error) {
		if l.tooMuch() || !l.places.TryAcquire(1) {
			return nil, status.Error(codes.Unavailable, notNow)
		}
		ctx, cancel := context.WithTimeout(ctx, holdAtMost)
		context.AfterFunc(ctx, func() { // 这一次调用完了，它的 ctx 就取消
			cancel()
			l.places.Release(1)
		})
		return ctx, nil
	})}, nil
}
