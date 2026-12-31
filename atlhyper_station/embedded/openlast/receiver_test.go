package openlast

import (
	"context"
	"net"
	"testing"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/receiver"
	"go.opentelemetry.io/collector/receiver/otlpreceiver"
	"go.opentelemetry.io/collector/receiver/receivertest"
)

func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func open(address string) bool {
	conn, err := net.Dial("tcp", address)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// threeSignals 一份设置建出来的链路、指标、日志三路
func threeSignals(t *testing.T, factory receiver.Factory, address string) []component.Component {
	t.Helper()
	cfg := factory.CreateDefaultConfig()
	err := confmap.NewFromStringMap(map[string]any{"protocols": map[string]any{"http": map[string]any{"endpoint": address}}}).Unmarshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, set := context.Background(), receivertest.NewNopSettings(factory.Type())
	traces, errTraces := factory.CreateTraces(ctx, set, cfg, consumertest.NewNop())
	metrics, errMetrics := factory.CreateMetrics(ctx, set, cfg, consumertest.NewNop())
	logs, errLogs := factory.CreateLogs(ctx, set, cfg, consumertest.NewNop())
	for _, err := range []error{errTraces, errMetrics, errLogs} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return []component.Component{traces, metrics, logs}
}

// 三路都准备好了才开口；官方的第一路起来就开了（哪天它自己改了，这个包就不用要了）
func TestFactory_OpensOnlyWhenEverySignalIsReady(t *testing.T) {
	for _, tc := range []struct {
		name      string
		factory   receiver.Factory
		openAfter int
	}{{"官方的", otlpreceiver.NewFactory(), 1}, {"这里的", NewFactory(), 3}} {
		t.Run(tc.name, func(t *testing.T) {
			for round := range 2 { // 停了再起一遍：上一遍的不留着
				address := freeAddress(t)
				signals := threeSignals(t, tc.factory, address)
				for i, s := range signals {
					if err := s.Start(context.Background(), componenttest.NewNopHost()); err != nil {
						t.Fatal(err)
					}
					if got, want := open(address), i+1 >= tc.openAfter; got != want {
						t.Errorf("第 %d 遍，起了 %d 路，开着 %v，应为 %v", round+1, i+1, got, want)
					}
				}
				for _, s := range signals {
					if err := s.Shutdown(context.Background()); err != nil {
						t.Error(err)
					}
				}
				if open(address) {
					t.Error("停了还开着")
				}
			}
		})
	}
}

// 端口被别的占着：开不了口要报出来，不能悄悄没有口
func TestFactory_ReportsPortInUse(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	signals := threeSignals(t, NewFactory(), taken.Addr().String())
	for i, s := range signals {
		if err := s.Start(context.Background(), componenttest.NewNopHost()); (err != nil) != (i == len(signals)-1) {
			t.Errorf("第 %d 路：%v", i+1, err)
		}
	}
	for _, s := range signals {
		if err := s.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	}
}
