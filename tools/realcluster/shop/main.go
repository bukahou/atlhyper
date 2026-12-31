// shop 真的集群里用的小应用：收 HTTP 请求、按要求慢一点或失败、可以再调下一个服务，每个请求往标准输出打一行，
// 用 OpenTelemetry 发链路（发到哪里、叫什么名字按标准的环境变量）。设了 LOAD_LISTEN 时它是发请求的那一个。
//
//	LISTEN        听在哪，不设是 :8080
//	NEXT          收到请求后再用同样的路径调它一次，如 http://api:8080
//	REDIS         收到请求后问它一次，如 single.data:6379
//	SAMPLE_ONE_IN 几个请求里留一个的链路，并按标准写明留下的比例；不设就全留
package main

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const (
	listen = ":8080"
	// SlowFor 路径是 /slow 时等多久再回；/fail 回 500，别的回 200
	slowFor = 700 * time.Millisecond
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if line := os.Getenv("LOG_LINE"); line != "" {
		go repeat(ctx, line)
	}
	if addr := os.Getenv("LOAD_LISTEN"); addr != "" {
		serve(ctx, addr, newLoad())
		return
	}
	shutdown, err := startTracing(ctx)
	if err != nil {
		log.Fatal(err)
	}
	serve(ctx, cmp.Or(os.Getenv("LISTEN"), listen), otelhttp.NewHandler(shop(os.Getenv("NEXT"), os.Getenv("REDIS")), "request", otelhttp.WithFilter(func(r *http.Request) bool { return r.URL.Path != "/healthz" })))
	flush, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := shutdown(flush); err != nil {
		log.Print(err)
	}
}

// repeat 往标准错误写同一行，每五秒一次：看容器的日志收不收得到
func repeat(ctx context.Context, line string) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		fmt.Fprintln(os.Stderr, line)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func serve(ctx context.Context, addr string, h http.Handler) {
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
	}()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func shop(next, redis string) http.Handler {
	client := &http.Client{Timeout: 5 * time.Second, Transport: otelhttp.NewTransport(http.DefaultTransport)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			return
		}
		status := http.StatusOK
		switch r.URL.Path {
		case "/slow":
			time.Sleep(slowFor)
		case "/fail":
			status = http.StatusInternalServerError
		default:
			if next != "" {
				if err := callNext(r.Context(), client, next+r.URL.Path); err != nil {
					status = http.StatusBadGateway
					log.Printf("level=ERROR msg=%q", err)
				}
			}
			if redis != "" { // 问不成不算这个请求失败：发出去多少、成了多少是别的几步在数的
				if err := pingRedis(r.Context(), redis); err != nil {
					log.Printf("level=ERROR msg=%q", err)
				}
			}
		}
		log.Printf("level=INFO msg=request path=%s status=%d", r.URL.Path, status)
		w.WriteHeader(status)
		fmt.Fprintln(w, http.StatusText(status))
	})
}

func callNext(ctx context.Context, client *http.Client, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= http.StatusInternalServerError {
		return fmt.Errorf("next answered %d", resp.StatusCode)
	}
	return nil
}

func startTracing(ctx context.Context) (func(context.Context) error, error) {
	exporter, err := otlptracegrpc.New(ctx)
	if err != nil {
		return nil, err
	}
	root := sdktrace.AlwaysSample()
	if text := os.Getenv("SAMPLE_ONE_IN"); text != "" {
		n, err := strconv.ParseUint(text, 10, 32)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("SAMPLE_ONE_IN=%q", text)
		}
		root = newOneIn(n)
	}
	provider := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter), sdktrace.WithSampler(sdktrace.ParentBased(root)))
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	return provider.Shutdown, nil
}

// oneIn n 个里留一个，留下的写明比例：tracestate 的 ot=th:<门槛>，编号的低 56 位不小于门槛的才留
// （opentelemetry.io/docs/specs/otel/trace/tracestate-probability-sampling）
type oneIn struct {
	threshold uint64
	state     trace.TraceState
}

func newOneIn(n uint64) oneIn {
	const all = uint64(1) << 56
	threshold := all - all/n
	state, err := trace.ParseTraceState(fmt.Sprintf("ot=th:%014x", threshold))
	if err != nil {
		panic(err)
	}
	return oneIn{threshold: threshold, state: state}
}

func (s oneIn) ShouldSample(p sdktrace.SamplingParameters) sdktrace.SamplingResult {
	if binary.BigEndian.Uint64(p.TraceID[8:])&(1<<56-1) < s.threshold {
		return sdktrace.SamplingResult{Decision: sdktrace.Drop}
	}
	return sdktrace.SamplingResult{Decision: sdktrace.RecordAndSample, Tracestate: s.state}
}

func (s oneIn) Description() string { return "oneIn" }
