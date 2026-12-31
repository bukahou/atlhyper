package main

import (
	"bufio"
	"net"
	"net/http/httptest"
	"strconv"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// fakeRedis 收到一行就回 answer
func fakeRedis(t *testing.T, answer string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			if line, _ := bufio.NewReader(conn).ReadString('\n'); line == "PING\r\n" {
				_, _ = conn.Write([]byte(answer))
			}
			conn.Close()
		}
	}()
	return l.Addr().String()
}

// 每个请求真的问一次 Redis，记成一段调用方的数据库段；问不成时那一段是失败的，请求照样回 200
func TestShopAsksRedis(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	before := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(before) })

	for answer, want := range map[string]codes.Code{"+PONG\r\n": codes.Unset, "-NOAUTH Authentication required.\r\n": codes.Error} {
		spans.Reset()
		addr := fakeRedis(t, answer)
		rec := httptest.NewRecorder()
		shop("", addr).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		got := spans.GetSpans()
		if rec.Code != 200 || len(got) != 1 || got[0].SpanKind != trace.SpanKindClient || got[0].Status.Code != want {
			t.Fatalf("%q：回 %d，段 %+v", answer, rec.Code, got)
		}
		host, port, _ := net.SplitHostPort(addr)
		number, _ := strconv.ParseInt(port, 10, 64)
		said := map[string]any{}
		for _, a := range got[0].Attributes {
			said[string(a.Key)] = a.Value.AsInterface()
		}
		if said["db.system.name"] != "redis" || said["server.address"] != host || said["server.port"] != number || said["db.namespace"] != "0" {
			t.Errorf("%v", said)
		}
	}
	spans.Reset()
	shop("", "").ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	if got := spans.GetSpans(); len(got) != 0 {
		t.Errorf("没有设 REDIS 的不该记：%+v", got)
	}
}
