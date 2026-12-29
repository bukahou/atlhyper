package apm

import (
	"math"
	"strings"
	"testing"
)

func TestSpanWeight(t *testing.T) {
	for _, c := range []struct {
		state string
		want  float64
	}{
		{"", 1},
		{"ot=th:0", 1},
		{"ot=th:8", 2},
		{"ot=th:c", 4},
		{"ot=th:fd70a4", 100},                   // 百分之一
		{"ot=th:e6666666666666", 10},            // 十分之一
		{"ot=rv:6e6d1a75832a2f;th:c", 4},        // 前面还有别的
		{"ot=th:c;rv:6e6d1a75832a2f", 4},        // 后面还有别的
		{"vendor=abc, ot=th:c ,congo=t61", 4},   // 别家的也在里面
		{"vendor=th:c", 1},                      // 别家的 th 不算
		{"xot=th:c", 1},                         // 名字要整个对上
		{"ot=xth:c", 1},                         // 同上
		{"ot=p:3;r:10", 1},                      // 早先试过的另一种约定，不认
		{"ot=th:zz", 1},                         // 写错了
		{"ot=th:123456789abcdef", 1},            // 超过 14 位
		{"ot=th:ffffffffffffff", MaxSpanWeight}, // 有人乱写
	} {
		if got := SpanWeight(c.state); math.Abs(got-c.want)/c.want > 1e-4 {
			t.Errorf("%q：一段抵 %v 个，应当是 %v", c.state, got, c.want)
		}
	}
}

// SQL 与 Go 认的是同一项；没有 tracestate 的不进那一串计算
func TestSQLSpanWeight(t *testing.T) {
	sql := SQLSpanWeight("t2.TraceState")
	for _, want := range []string{"if(t2.TraceState = '', 1.,", "least(10000.,", "72057594037927936. / (72057594037927936 - ", "extract(concat(',', t2.TraceState), ',[ \t]*ot=([^,]*)')", "';th:([0-9a-f]+)[; \t]')", ") > 14, 1.,", ", 14, '0')"} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL 里没有 %q：%s", want, sql)
		}
	}
	if strings.ContainsAny(sql, `\?{}`) {
		t.Errorf("SQL 里有反斜杠（ClickHouse 当成转义）、问号（驱动当成参数的位置）或花括号（同一行里还有冒号时，驱动当成带名字的参数）：%s", sql)
	}
}

func TestEstimated(t *testing.T) {
	if got := WeightOf(18, 180); got != 10 {
		t.Errorf("收到 18 个、一共 180 个：抵 %v 个", got)
	}
	for _, c := range []struct {
		received  int64
		estimated float64
	}{{100, 100}, {100, 0}, {0, 0}, {1000000, 1000000.2}} {
		if got := WeightOf(c.received, c.estimated); got != 0 {
			t.Errorf("没有采样（%d、%v）却抵 %v 个", c.received, c.estimated, got)
		}
	}
	s := APMService{SpanCount: 18, ErrorCount: 3, Weight: 10}
	if s.EstimatedRequests() != 180 || s.EstimatedErrors() != 30 {
		t.Errorf("一共 %d 个、失败 %d 个", s.EstimatedRequests(), s.EstimatedErrors())
	}
	old := OperationStats{SpanCount: 18, ErrorCount: 3} // 没有采样、旧版 Station 不带
	if old.EstimatedRequests() != 18 || old.EstimatedErrors() != 3 {
		t.Errorf("没带的不能变：%d、%d", old.EstimatedRequests(), old.EstimatedErrors())
	}
	h := RequestStats{Count: 50}
	if h.Total() != 50 {
		t.Errorf("存着的旧的小时：%v", h.Total())
	}
	h.Estimated = 500
	if h.Total() != 500 {
		t.Errorf("一共 %v", h.Total())
	}
}
