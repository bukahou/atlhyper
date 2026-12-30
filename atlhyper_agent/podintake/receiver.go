package podintake

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sync"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componentstatus"
	"go.opentelemetry.io/collector/config/confighttp"
	"go.opentelemetry.io/collector/config/configmiddleware"
	"go.opentelemetry.io/collector/config/confignet"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/extension/extensionmiddleware"
	"go.opentelemetry.io/collector/receiver"
	"go.opentelemetry.io/collector/receiver/otlpreceiver"
	"google.golang.org/grpc"

	"AtlHyper/atlhyper_agent/samenode"
)

var receiverType = component.MustNewType("pod_intake")

// Config 由 atlhyper_station/collectorconfig 生成
type Config struct {
	GRPC string `mapstructure:"grpc"` // 两个口听在哪，主机:端口
	HTTP string `mapstructure:"http"`
	// Limit 限着同时收几个请求的那个部件（intake_limit）
	Limit component.ID `mapstructure:"limit"`

	shared *shared // 三种信号共用一个；由 NewFactory 的默认值给
}

func (c *Config) Validate() error {
	var problems []error
	for name, address := range map[string]string{"grpc": c.GRPC, "http": c.HTTP} {
		if host, _, err := net.SplitHostPort(address); err != nil || host == "" {
			problems = append(problems, fmt.Errorf("%s 要写成 主机:端口，现在是 %q", name, address))
		}
	}
	if c.Limit == (component.ID{}) {
		problems = append(problems, errors.New("没有写 limit：由哪个部件限着同时收几个"))
	}
	return errors.Join(problems...)
}

// NewFactory 部件 pod_intake
func NewFactory() receiver.Factory { return newFactory(samenode.NewFinder()) }

func newFactory(finder finder) receiver.Factory {
	return receiver.NewFactory(receiverType, func() component.Config { return &Config{shared: &shared{finder: finder}} },
		receiver.WithTraces(func(ctx context.Context, set receiver.Settings, cfg component.Config, next consumer.Traces) (receiver.Traces, error) {
			c := cfg.(*Config)
			next, err := stampTraces(next)
			if err != nil {
				return nil, err
			}
			return c.shared.add(c, set, func(set receiver.Settings, official component.Config) (component.Component, error) {
				return otlp.CreateTraces(ctx, set, official, next)
			})
		}, component.StabilityLevelStable),
		receiver.WithMetrics(func(ctx context.Context, set receiver.Settings, cfg component.Config, next consumer.Metrics) (receiver.Metrics, error) {
			c := cfg.(*Config)
			next, err := stampMetrics(next)
			if err != nil {
				return nil, err
			}
			return c.shared.add(c, set, func(set receiver.Settings, official component.Config) (component.Component, error) {
				return otlp.CreateMetrics(ctx, set, official, next)
			})
		}, component.StabilityLevelStable),
		receiver.WithLogs(func(ctx context.Context, set receiver.Settings, cfg component.Config, next consumer.Logs) (receiver.Logs, error) {
			c := cfg.(*Config)
			next, err := stampLogs(next)
			if err != nil {
				return nil, err
			}
			return c.shared.add(c, set, func(set receiver.Settings, official component.Config) (component.Component, error) {
				return otlp.CreateLogs(ctx, set, official, next)
			})
		}, component.StabilityLevelStable))
}

type finder interface {
	Find(netip.Addr) (samenode.Where, error)
}

// otlp 官方的接收器
var otlp = otlpreceiver.NewFactory()

// tapName 接在官方接收器口上的那一个（tap）的名字，只在这个包里用
var tapName = component.MustNewID("pod_intake_tap")

// shared 一份配置对着一个官方的接收器，三种信号共用
type shared struct {
	finder   finder
	address  string // HTTP 的口听在哪
	official *otlpreceiver.Config
	inner    component.Component // 官方的：几种信号建出来的是同一个，起停一次就行
	gate     *gate
	tap      *tap
	http     *http.Server
	set      receiver.Settings
	serving  sync.WaitGroup

	start, stop       sync.Once
	startErr, stopErr error
}

type createOfficial func(receiver.Settings, component.Config) (component.Component, error)

func (s *shared) add(cfg *Config, set receiver.Settings, create createOfficial) (component.Component, error) {
	if s.official == nil {
		s.set = set
		s.gate = &gate{find: s.finder.Find, logger: set.Logger}
		s.tap = &tap{gate: s.gate}
		s.official, s.address = officialConfig(cfg), cfg.HTTP
	}
	set.ID = component.NewIDWithName(otlp.Type(), set.ID.String())
	inner, err := create(set, s.official)
	if err != nil {
		return nil, err
	}
	s.inner = inner
	return s, nil
}

// officialConfig 与应用直接送 Station 时一样的设置（一次最多送多大也一样），多挂两个中间的部件。
//
// HTTP 的服务由官方的建、口也由它开，中间没有地方可以看连接是从哪来的。所以它自己的那个口开在一个没有人用的地方，
// 做事的那一串由 tap 拿过来，接在我们自己开的、有人看着的口上（见 Start）
func officialConfig(cfg *Config) *otlpreceiver.Config {
	official := otlp.CreateDefaultConfig().(*otlpreceiver.Config)
	middlewares := []configmiddleware.Config{{ID: tapName}, {ID: cfg.Limit}} // 先后不能换：拿过来的那一串里要有限量的
	g := official.Protocols.GRPC.GetOrInsertDefault()
	g.NetAddr.Endpoint, g.Middlewares = cfg.GRPC, middlewares
	h := official.Protocols.HTTP.GetOrInsertDefault()
	h.ServerConfig.NetAddr = confignet.AddrConfig{Transport: confignet.TransportTypeUnix, Endpoint: "@atlhyper-unused-" + rand.Text()} // @ 开头的不是文件
	h.ServerConfig.Middlewares = middlewares
	return official
}

// Start 官方的接收器先起：gRPC 的口就是它开的；它把 HTTP 要做的那一串接好之后，换到我们自己的口上来
func (s *shared) Start(ctx context.Context, host component.Host) error {
	s.start.Do(func() { s.startErr = s.startOnce(ctx, host) })
	return s.startErr
}

func (s *shared) startOnce(ctx context.Context, host component.Host) error {
	if err := s.inner.Start(ctx, hostWithTap{host, s.tap}); err != nil {
		return err
	}
	server := confighttp.NewDefaultServerConfig()
	server.NetAddr = confignet.AddrConfig{Transport: confignet.TransportTypeTCP, Endpoint: s.address}
	server.WriteTimeout, server.IdleTimeout = 0, 0 // 与官方的一样：回得晚不是错；应用隔一分钟才送一次的，连接也留着
	var err error
	if s.http, err = server.ToServer(ctx, nil, s.set.TelemetrySettings, s.tap.handler); err != nil {
		return errors.Join(err, s.inner.Shutdown(ctx))
	}
	s.http.ConnContext = rememberOrigin
	listener, err := server.ToListener(ctx)
	if err != nil {
		return errors.Join(err, s.inner.Shutdown(ctx))
	}
	s.serving.Go(func() {
		if err := s.http.Serve(s.gate.guard(listener)); !errors.Is(err, http.ErrServerClosed) {
			componentstatus.ReportStatus(host, componentstatus.NewFatalErrorEvent(err))
		}
	})
	return nil
}

// Shutdown 先不收新的，手里的几个做完；后面的管道这时还没有停
func (s *shared) Shutdown(ctx context.Context) error {
	s.stop.Do(func() {
		if s.http != nil {
			s.stopErr = s.http.Shutdown(ctx)
			s.serving.Wait()
		}
		if s.inner != nil {
			s.stopErr = errors.Join(s.stopErr, s.inner.Shutdown(ctx))
		}
	})
	return s.stopErr
}

// tap 接在官方接收器口上的部件：gRPC 的加上握手时看从哪来；HTTP 的把做事的那一串拿走，它自己的口上什么都不做
type tap struct {
	component.StartFunc
	component.ShutdownFunc
	gate    *gate
	handler http.Handler
}

func (t *tap) GetGRPCServerOptions(context.Context) ([]grpc.ServerOption, error) {
	return []grpc.ServerOption{grpc.Creds(t.gate.credentials())}, nil
}

func (t *tap) GetHTTPHandler(context.Context) (extensionmiddleware.WrapHTTPHandlerFunc, error) {
	return func(_ context.Context, handler http.Handler) (http.Handler, error) {
		t.handler = handler
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "not here", http.StatusForbidden)
		}), nil
	}, nil
}

// hostWithTap 官方的接收器按名字找中间的部件：多给它一个 tap
type hostWithTap struct {
	component.Host
	tap *tap
}

func (h hostWithTap) GetExtensions() map[component.ID]component.Component {
	all := map[component.ID]component.Component{tapName: h.tap}
	for id, extension := range h.Host.GetExtensions() {
		all[id] = extension
	}
	return all
}

// Report 官方的接收器中途坏了照样报给采集器
func (h hostWithTap) Report(event *componentstatus.Event) {
	componentstatus.ReportStatus(h.Host, event)
}
