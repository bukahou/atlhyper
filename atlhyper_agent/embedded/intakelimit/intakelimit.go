// Package intakelimit 采集器的部件 intake_limit：几个接收口合起来，同一刻最多收几个请求，多的回「稍后再送」。
//
// 收应用数据的口与机器自己的指标在同一个进程里。应用一下子送来很多时，请求的正文与解开之后的样子都在内存里，
// 采集器自带的内存上限一秒才看一次、而且是解开之后才看，挡不住：要在读正文之前就不收。
package intakelimit

import (
	"context"
	"errors"
	"net/http"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/extension/extensionmiddleware"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/tap"
)

var extensionType = component.MustNewType("intake_limit")

// Config 由 atlhyper_agent/machineconfig 生成
type Config struct {
	MaxRequests int `mapstructure:"max_requests"`
}

func (c *Config) Validate() error {
	if c.MaxRequests < 1 {
		return errors.New("max_requests 要大于 0")
	}
	return nil
}

// NewFactory 部件 intake_limit
func NewFactory() extension.Factory {
	return extension.NewFactory(extensionType, func() component.Config { return &Config{} },
		func(_ context.Context, _ extension.Settings, cfg component.Config) (extension.Extension, error) {
			return &limit{places: make(chan struct{}, cfg.(*Config).MaxRequests)}, nil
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
	places chan struct{}
}

var (
	_ extensionmiddleware.HTTPServer = (*limit)(nil)
	_ extensionmiddleware.GRPCServer = (*limit)(nil)
)

// GetHTTPHandler 满了时等一会儿，还是满的回 503：OTLP 的客户端会隔一会儿再送
func (l *limit) GetHTTPHandler(context.Context) (extensionmiddleware.WrapHTTPHandlerFunc, error) {
	return func(_ context.Context, next http.Handler) (http.Handler, error) {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			timeout := time.NewTimer(waitForPlace)
			defer timeout.Stop()
			select {
			case l.places <- struct{}{}:
			case <-r.Context().Done():
				return
			case <-timeout.C:
				w.Header().Set("Retry-After", "1")
				http.Error(w, "too much at once, send it again a little later", http.StatusServiceUnavailable)
				return
			}
			defer func() { <-l.places }()
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(holdAtMost))
			next.ServeHTTP(w, r)
		}), nil
	}, nil
}

// GetGRPCServerOptions 在读正文之前看：满了当场回 UNAVAILABLE，客户端同样会再送。这里不能等，等的是整条连接
func (l *limit) GetGRPCServerOptions(context.Context) ([]grpc.ServerOption, error) {
	return []grpc.ServerOption{grpc.InTapHandle(func(ctx context.Context, _ *tap.Info) (context.Context, error) {
		select {
		case l.places <- struct{}{}:
			ctx, cancel := context.WithTimeout(ctx, holdAtMost)
			context.AfterFunc(ctx, func() { // 这一次调用完了，它的 ctx 就取消
				cancel()
				<-l.places
			})
			return ctx, nil
		default:
			return nil, status.Error(codes.Unavailable, "too much at once, send it again a little later")
		}
	})}, nil
}
