package main

import (
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// 要几个就是几个，慢的、失败的都匀着放
func TestPathOf(t *testing.T) {
	for _, c := range [][3]int{{600, 60, 30}, {10, 10, 0}, {7, 0, 7}, {1, 0, 0}, {13, 5, 8}} {
		got := map[string]int{}
		for i := range c[0] {
			got[pathOf(i, c[0], c[1], c[2])]++
		}
		if got["/slow"] != c[1] || got["/fail"] != c[2] || got["/"] != c[0]-c[1]-c[2] {
			t.Errorf("%v：%v", c, got)
		}
	}
	for i := range 60 { // 每 10 个里都有一个慢的
		slow := 0
		for k := range 10 {
			if pathOf(i*10+k, 600, 60, 30) == "/slow" {
				slow++
			}
		}
		if slow != 1 {
			t.Fatalf("第 %d 段有 %d 个慢的", i, slow)
		}
	}
}

// 十个里留一个：门槛的写法、留下的比例
func TestOneIn(t *testing.T) {
	s := newOneIn(10)
	if got := s.state.Get("ot"); got != "th:e6666666666667" {
		t.Errorf("写明的比例：%s", got)
	}
	kept := 0
	for i := range 10000 {
		var p sdktrace.SamplingParameters
		p.TraceID[9], p.TraceID[10] = byte(i*65536/10000>>8), byte(i*65536/10000)
		if s.ShouldSample(p).Decision == sdktrace.RecordAndSample {
			kept++
		}
	}
	if kept < 990 || kept > 1010 {
		t.Errorf("一万个里留了 %d 个", kept)
	}
}
