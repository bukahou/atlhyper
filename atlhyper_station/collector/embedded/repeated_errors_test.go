package embedded

import (
	"bufio"
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// lockedRedis 一个要密码的 Redis：问什么都说要先登录。返回地址与被问过几次
func lockedRedis(t *testing.T) (address string, asked *atomic.Int64) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	asked = &atomic.Int64{}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				for lines := bufio.NewScanner(conn); lines.Scan(); {
					if line := lines.Text(); line != "" && line[0] == '*' { // 一条命令的开头
						asked.Add(1)
						if _, err := conn.Write([]byte("-NOAUTH Authentication required.\r\n")); err != nil {
							return
						}
					}
				}
			}()
		}
	}()
	return listener.Addr().String(), asked
}

// 要密码的 Redis 一直收不到：报错只记一次，照样每次去问
func TestReceivers_SameErrorOnce(t *testing.T) {
	factories, err := Components()
	if err != nil {
		t.Fatal(err)
	}
	kind := component.MustNewType("redis")
	factory := factories.Receivers[kind]
	address, asked := lockedRedis(t)
	cfg := factory.CreateDefaultConfig()
	if err := confmap.NewFromStringMap(map[string]any{"endpoint": address, "collection_interval": "10ms", "initial_delay": "1ms"}).Unmarshal(cfg); err != nil {
		t.Fatal(err)
	}
	core, lines := observer.New(zapcore.InfoLevel)
	telemetry := componenttest.NewNopTelemetrySettings()
	telemetry.Logger = zap.New(core)
	next, err := consumer.NewMetrics(func(context.Context, pmetric.Metrics) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	redis, err := factory.CreateMetrics(t.Context(), receiver.Settings{ID: component.NewID(kind), TelemetrySettings: telemetry}, cfg, next)
	if err != nil {
		t.Fatal(err)
	}
	if err := redis.Start(t.Context(), componenttest.NewNopHost()); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); asked.Load() < 30 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if err := redis.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if said := lines.FilterLevelExact(zapcore.ErrorLevel).Len(); said != 1 || asked.Load() < 30 {
		t.Errorf("问了 %d 次，记了 %d 行报错，应当只有一行", asked.Load(), said)
	}
}
