package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	_ "net/http/pprof" // 剖析挂在默认的 mux 上
	"net/url"
	"os"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"k8s.io/client-go/tools/clientcmd"

	agent "AtlHyper/atlhyper_agent_v2"
	agentconfig "AtlHyper/atlhyper_agent_v2/config"
	master "AtlHyper/atlhyper_master_v2"
	masterconfig "AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/processor"
	"AtlHyper/common/logger"
)

// debugAddrEnv 剖析与处理时长开在哪个地址（run 给）
const debugAddrEnv = "BIGCLUSTER_DEBUG_ADDR"

func serveDebug() error {
	l, err := net.Listen("tcp", os.Getenv(debugAddrEnv))
	if err != nil {
		return fmt.Errorf("剖析端口: %w", err)
	}
	go func() { _ = http.Serve(l, nil) }()
	return nil
}

// runAgent 与 cmd/atlhyper_agent_v2 一样起 Agent，另开剖析端口；K8s 接口与主控不在本机就不起
func runAgent() error {
	agentconfig.LoadConfig()
	cfg := agentconfig.GlobalConfig
	rest, err := clientcmd.BuildConfigFromFlags("", cfg.Kubernetes.KubeConfig)
	if err != nil {
		return fmt.Errorf("读 kubeconfig: %w", err)
	}
	for _, target := range []string{rest.Host, cfg.Master.URL} {
		if err := onLoopback(target); err != nil {
			return err
		}
	}
	if cfg.Kubernetes.KubeConfig == "" || cfg.ClickHouse.Endpoint != "" {
		return fmt.Errorf("只能连假接口：kubeconfig 要给、ClickHouse 不能给")
	}
	logger.Init(logger.Config{Level: cfg.Log.Level, Format: cfg.Log.Format})
	if err := serveDebug(); err != nil {
		return err
	}
	a, err := agent.New()
	if err != nil {
		return err
	}
	return a.Run(context.Background())
}

func onLoopback(target string) error {
	u, err := url.Parse(target)
	if err != nil {
		return fmt.Errorf("地址 %q: %w", target, err)
	}
	if ip := net.ParseIP(u.Hostname()); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("%s 不是本机的地址，不起", target)
	}
	return nil
}

// runMaster 与 cmd/atlhyper_master_v2 一样起主控，另开剖析端口；处理一份快照用了多久从它自己的指标读
func runMaster() error {
	masterconfig.LoadConfig()
	cfg := masterconfig.GlobalConfig
	logger.Init(logger.Config{Level: cfg.Log.Level, Format: cfg.Log.Format})
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	http.HandleFunc("/processing", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(readProcessing(r.Context(), reader))
	})
	if err := serveDebug(); err != nil {
		return err
	}
	m, err := master.NewMaster()
	if err != nil {
		return err
	}
	return m.Run(context.Background())
}

// processing 主控启动以来处理了几份快照、一共多久、最久一份、几份没轮到就被换掉
type processing struct {
	Count      uint64  `json:"count"`
	Seconds    float64 `json:"seconds"`
	MaxSeconds float64 `json:"maxSeconds"`
	Superseded int64   `json:"superseded"`
}

func readProcessing(ctx context.Context, reader *sdkmetric.ManualReader) (out processing) {
	var data metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &data); err != nil {
		return out
	}
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			switch d := m.Data.(type) {
			case metricdata.Histogram[float64]:
				if m.Name != processor.SnapshotDurationMetric {
					continue
				}
				for _, p := range d.DataPoints {
					out.Count += p.Count
					out.Seconds += p.Sum
					if v, ok := p.Max.Value(); ok {
						out.MaxSeconds = max(out.MaxSeconds, v)
					}
				}
			case metricdata.Sum[int64]:
				if m.Name == processor.SnapshotsSupersededMetric {
					for _, p := range d.DataPoints {
						out.Superseded += p.Value
					}
				}
			}
		}
	}
	return out
}
