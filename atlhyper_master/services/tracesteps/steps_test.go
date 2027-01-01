package tracesteps

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
)

var t0 = time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)

// at 一段：编号、上级、服务、种类、从多少毫秒起、多长
func at(id, parent, service, kind string, from, ms float64) apm.Span {
	return apm.Span{SpanId: id, ParentSpanId: parent, ServiceName: service, SpanKind: kind, SpanName: "op-" + id, Timestamp: t0.Add(time.Duration(from * float64(time.Millisecond))), DurationMs: ms,
		Resource: apm.SpanResource{NamespaceName: "shop", Environment: "prod"}}
}

func query(id, parent, service string, from, ms float64, system, verb, table, statement string) apm.Span {
	s := at(id, parent, service, apm.SpanKindClient, from, ms)
	s.DB = &apm.SpanDB{System: system, Operation: verb, Table: table, Statement: statement}
	return s
}

func detail(ms float64, spans ...apm.Span) *apm.TraceDetail {
	return &apm.TraceDetail{DurationMs: ms, Spans: apm.LayoutSpans(spans)}
}

// lines 每一步写成「缩进 种类 服务 做什么 从+长 (对方 N)」
func lines(v model.TraceSteps) string {
	out := []string{}
	for _, s := range v.Steps {
		line := fmt.Sprintf("%s%s %s %s %v+%v", strings.Repeat("  ", s.Depth), s.Kind, v.Services[s.Service].Name, s.Text, s.OffsetMs, s.DurationMs)
		if s.CalleeMs != nil {
			line += fmt.Sprintf(" 对方%v", *s.CalleeMs)
		}
		if s.Failed {
			line += " 出错"
		}
		if s.Slowest {
			line += " 最慢"
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func expectLines(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("得到\n%s\nwant\n%s", got, want)
	}
}

const (
	server, client, internal = apm.SpanKindServer, apm.SpanKindClient, apm.SpanKindInternal
)

func TestOf_TwoSidesOfOneCallAreOneStep(t *testing.T) {
	v := Of(detail(100,
		at("a", "", "gateway", server, 0, 100),
		at("b", "a", "gateway", client, 10, 60), at("c", "b", "media", server, 12, 55),
		query("d", "c", "media", 15, 50, "mysql", "SELECT", "drama", "SELECT * FROM drama"),
		at("e", "a", "gateway", internal, 80, 5),
		at("f", "a", "gateway", client, 90, 8), // 对方没有记录
	))
	expectLines(t, lines(v), strings.Join([]string{
		"service gateway op-a 0+100",
		"  service media op-c 10+60 对方55",
		"    database media select drama 15+50 最慢",
		"  internal gateway op-e 80+5",
		"  external gateway op-f 90+8",
	}, "\n"))
	if v.Steps[1].ID != "c" || v.Steps[1].CallerID != "b" {
		t.Errorf("合成的一步指着 %s / %s，want c / b", v.Steps[1].ID, v.Steps[1].CallerID)
	}
}

// 一次调用在对方留了两段（重试），说不准是哪一段：各写各的；同一个服务自己调自己的也不合
func TestOf_NotMergedWhenUnsure(t *testing.T) {
	v := Of(detail(100,
		at("a", "", "gateway", server, 0, 100),
		at("b", "a", "gateway", client, 0, 40), at("c1", "b", "media", server, 1, 10), at("c2", "b", "media", server, 20, 15),
		at("d", "a", "gateway", client, 50, 20), at("e", "d", "gateway", server, 51, 18),
	))
	expectLines(t, lines(v), strings.Join([]string{
		"service gateway op-a 0+100 最慢",
		"  external gateway op-b 0+40",
		"    service media op-c1 1+10",
		"    service media op-c2 20+15",
		"  external gateway op-d 50+20",
		"    service gateway op-e 51+18",
	}, "\n"))
}

func TestOf_FailedOnEitherSide(t *testing.T) {
	b := at("b", "a", "gateway", client, 10, 60)
	b.StatusCode = apm.StatusCodeError
	v := Of(detail(100, at("a", "", "gateway", server, 0, 100), b, at("c", "b", "media", server, 12, 55)))
	if !v.Steps[1].Failed || v.Steps[0].Failed {
		t.Errorf("调用方记了出错：这一步出错、别的不算\n%s", lines(v))
	}
}

func TestOf_RunsOfSmallCalls(t *testing.T) {
	bad := query("q5", "a", "media", 40, 1, "mysql", "SELECT", "tag", "SELECT * FROM tag WHERE id = 5")
	bad.StatusCode = apm.StatusCodeError
	v := Of(detail(100,
		at("a", "", "media", server, 0, 100),
		query("r1", "a", "media", 1, 1, "redis", "GET", "", ""), query("r2", "a", "media", 3, 1, "redis", "SET", "", ""), query("r3", "a", "media", 5, 1, "redis", "GET", "", ""),
		query("q1", "a", "media", 10, 2, "mysql", "SELECT", "tag", "SELECT * FROM tag WHERE id = 1"), query("q2", "a", "media", 14, 4, "mysql", "SELECT", "tag", "SELECT * FROM tag WHERE id = 2"),
		query("q3", "a", "media", 20, 2, "mysql", "SELECT", "tag", "SELECT name FROM tag"), // 另一条语句
		query("q4", "a", "media", 30, 1, "mysql", "SELECT", "tag", "SELECT * FROM tag WHERE id = 4"), bad,
	))
	want := "[{r1 3 get · set 5} {q1 2 select tag 8}]"
	if got := fmt.Sprint(v.Runs); got != want {
		t.Errorf("收成一行的 %s\nwant %s", got, want)
	}
}

func TestOf_TimePerServiceAndSlowPath(t *testing.T) {
	v := Of(detail(100,
		at("a", "", "gateway", server, 0, 100),
		at("b", "a", "gateway", client, 10, 60), at("c", "b", "media", server, 12, 55), query("d", "c", "media", 15, 50, "mysql", "SELECT", "drama", ""),
		at("e", "a", "gateway", client, 75, 10), at("f", "e", "auth", server, 76, 8),
	))
	got := ""
	for _, s := range v.Services {
		got += fmt.Sprintf("%s %v %v%% %s；", s.Name, s.Ms, s.Pct, s.Mostly)
	}
	if want := "media 60 60% database；gateway 30 30% own；auth 10 10% own；"; got != want {
		t.Errorf("时间花在 %s\nwant %s", got, want)
	}
	if v.Others.Steps != 1 || v.Others.Ms != 10 {
		t.Errorf("最费时的路以外 %+v，want 1 步 10 毫秒（auth）", v.Others)
	}
}

func TestOf_PathThroughServices(t *testing.T) {
	v := Of(detail(100,
		at("a", "", "gateway", server, 0, 100),
		at("b", "a", "gateway", client, 0, 60), at("c", "b", "library", server, 1, 55),
		at("d", "c", "library", internal, 2, 50), at("e", "d", "library", client, 3, 20), at("f", "e", "media", server, 4, 15),
		query("q", "f", "media", 5, 10, "mysql", "SELECT", "drama", ""),
		at("g", "a", "gateway", client, 70, 20), at("h", "g", "media", server, 71, 15),
	))
	cols := ""
	for _, n := range v.Path.Nodes {
		name := n.Target
		if n.Service >= 0 {
			name = v.Services[n.Service].Name
		}
		cols += fmt.Sprintf("%s=%d ", name, n.Column)
	}
	if want := "gateway=0 library=1 media=2 mysql=3 "; cols != want || v.Path.Columns != 4 {
		t.Errorf("每一块在第几列 %s（%d 列）\nwant %s（media 在调它的里最靠右的 library 后面）", cols, v.Path.Columns, want)
	}
	if len(v.Path.Links) != 4 {
		t.Errorf("线 %+v，want 4 条（同一个服务里面的不画）", v.Path.Links)
	}
}

// 环、上级不在链路里、一段都没有：不卡住、不丢段
func TestOf_OddShapes(t *testing.T) {
	if v := Of(&apm.TraceDetail{}); len(v.Steps) != 0 || v.Runs == nil || v.Path.Nodes == nil {
		t.Errorf("没有段：%+v", v)
	}
	loop := &apm.TraceDetail{DurationMs: 10, Spans: []apm.Span{at("x", "y", "a", client, 0, 10), at("y", "x", "b", server, 0, 9), at("z", "gone", "c", server, 0, 1)}}
	if v := Of(loop); len(v.Steps) < 2 {
		t.Errorf("环里的段丢了：\n%s", lines(v))
	}
}

func TestOf_Text(t *testing.T) {
	rpc := at("r", "", "media", server, 0, 1)
	rpc.RPC = &apm.SpanRPC{System: "grpc", Service: "shop.media.v1.MusicService", Method: "ListAlbums"}
	long := query("l", "", "media", 0, 1, "postgresql", "", "", "WITH recent AS (\n  SELECT id FROM orders WHERE created_at > now() - interval '1 day') SELECT count(*) FROM recent")
	bare := query("b", "", "media", 0, 1, "redis", "GET", "", "")
	for _, c := range []struct {
		span apm.Span
		want string
	}{{rpc, "MusicService/ListAlbums"}, {long, "WITH recent AS ( SELECT id FROM orders WHERE created_at > no…"}, {bare, "get"}} {
		if got, _ := textOf(&c.span); got != c.want {
			t.Errorf("%s 写成 %q，want %q", c.span.SpanId, got, c.want)
		}
	}
}

// 每一块被调用几次、一共等了多久：media 有两个调用方（各算各的再加起来），没人调的是 0
func TestOf_PathCallsPerNode(t *testing.T) {
	v := Of(detail(100,
		at("a", "", "gateway", server, 0, 100),
		at("b", "a", "gateway", client, 0, 60), at("c", "b", "library", server, 1, 55.333),
		at("e", "c", "library", client, 3, 20.126), at("f", "e", "media", server, 4, 15.1),
		query("q", "f", "media", 5, 10.005, "mysql", "SELECT", "drama", ""), query("r", "f", "media", 16, 0.014, "mysql", "SELECT", "drama", ""),
		at("g", "a", "gateway", client, 70, 20), at("h", "g", "media", server, 71, 15.3),
		at("k", "a", "gateway", client, 91, 7), at("l", "k", "media", server, 92, 5.2),
	))
	got := ""
	for _, n := range v.Path.Nodes {
		name := n.Target
		if n.Service >= 0 {
			name = v.Services[n.Service].Name
		}
		got += fmt.Sprintf("%s %d 次 %v ms\n", name, n.Calls, n.WaitMs)
	}
	expectLines(t, got, "gateway 0 次 0 ms\nlibrary 1 次 60 ms\nmedia 3 次 47.13 ms\nmysql 2 次 10.02 ms\n")
}
