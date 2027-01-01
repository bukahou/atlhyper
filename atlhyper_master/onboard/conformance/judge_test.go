package conformance

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// baseService 什么都按现行约定报全的服务（各用例在它上面改）
func baseService() apm.ServiceConformance {
	return apm.ServiceConformance{
		Namespace: "shop", Name: "checkout", Environment: "prod",
		ResourceKeys: []string{"service.name", "service.namespace", "deployment.environment.name", "service.version",
			"service.instance.id", "k8s.namespace.name", "k8s.pod.name", "host.name", "telemetry.sdk.language",
			"vcs.repository.url.full", "vcs.ref.head.revision"},
		SpanKinds: []apm.ConformanceSpanKind{
			{Kind: apm.SpanKindServer, Spans: 100, Keys: []string{"http.request.method", "http.response.status_code", "http.route", "url.path"}},
			{Kind: apm.SpanKindClient, Spans: 50, Keys: []string{"http.request.method", "http.response.status_code", "server.address", "url.full",
				"rpc.system.name", "rpc.method", "rpc.status_code", "db.system.name", "db.namespace", "db.query.text"}},
		},
		ErrorSpans: 3, ExceptionEvents: 3, VersionSpans: 150,
		Logs: 40, LogsWithTrace: 30, LogExceptions: 2,
		Metrics: []apm.ConformanceMetric{{Name: "go.goroutine.count", Type: apm.MetricTypeSum}, {Name: "go.memory.used", Type: apm.MetricTypeSum}},
	}
}

func itemOf(t *testing.T, r Result, key string) model.ConformanceItem {
	t.Helper()
	for _, it := range r.Items {
		if it.Key == key {
			return it
		}
	}
	t.Fatalf("没有检查项 %s", key)
	return model.ConformanceItem{}
}

func withKeys(keys []string, drop []string, add ...string) []string {
	out := []string{}
	for _, k := range keys {
		skip := false
		for _, d := range drop {
			if k == d {
				skip = true
			}
		}
		if !skip {
			out = append(out, k)
		}
	}
	return append(out, add...)
}

func setKind(s *apm.ServiceConformance, kind string, keys []string) {
	for i := range s.SpanKinds {
		if s.SpanKinds[i].Kind == kind {
			s.SpanKinds[i].Keys = keys
			return
		}
	}
	s.SpanKinds = append(s.SpanKinds, apm.ConformanceSpanKind{Kind: kind, Spans: 1, Keys: keys})
}

func dropKind(s *apm.ServiceConformance, kind string) {
	var out []apm.ConformanceSpanKind
	for _, k := range s.SpanKinds {
		if k.Kind != kind {
			out = append(out, k)
		}
	}
	s.SpanKinds = out
}

// eachRowCase 判定表的一行：在 baseService 上改一处，看某一项的结果
type eachRowCase struct {
	name    string
	mutate  func(s *apm.ServiceConformance)
	key     string
	state   string
	grade   string
	seen    string // 逗号连起来；"-" 不比
	wanted  string
	affects string // "-" 不比
	note    string // 要有这条说明
}

// eachRowCases 判定表每一行（TestJudge_EachRow 逐行核对；TestJudge_CodesInSpec 拿它们的结果核对规格的枚举）
func eachRowCases() []eachRowCase {
	return []eachRowCase{
		{"服务名：有", nil, "service.name", "present", "ok", "service.name", "", "", ""},
		{"服务名：SDK 默认名算缺", func(s *apm.ServiceConformance) { s.Name = "unknown_service:java" }, "service.name", "missing", "missing", "", "service.name", "per_service", "sdk_default_name"},
		{"服务命名空间：有", nil, "service.namespace", "present", "ok", "service.namespace", "", "", ""},
		{"服务命名空间：缺（AtlHyper 用 K8s 命名空间代替）", func(s *apm.ServiceConformance) {
			s.ResourceKeys = withKeys(s.ResourceKeys, []string{"service.namespace"})
		},
			"service.namespace", "missing", "missing", "", "service.namespace", "same_name_split", "namespace_fallback_k8s"},
		{"环境：现行名", nil, "deployment.environment.name", "present", "ok", "deployment.environment.name", "", "", ""},
		{"环境：旧名", func(s *apm.ServiceConformance) {
			s.ResourceKeys = withKeys(s.ResourceKeys, []string{"deployment.environment.name"}, "deployment.environment")
		}, "deployment.environment.name", "legacy", "legacy", "deployment.environment", "deployment.environment.name", "", ""},
		{"环境：缺", func(s *apm.ServiceConformance) {
			s.ResourceKeys = withKeys(s.ResourceKeys, []string{"deployment.environment.name"})
		},
			"deployment.environment.name", "missing", "missing", "", "deployment.environment.name", "environment_split", ""},
		{"版本：应用自报", nil, "service.version", "present", "ok", "service.version", "", "", ""},
		{"版本：缺", func(s *apm.ServiceConformance) {
			s.ResourceKeys = withKeys(s.ResourceKeys, []string{"service.version"})
			s.VersionSpans = 0
		}, "service.version", "missing", "missing", "", "service.version", "release_compare,code_changes,regression_origin", ""},
		{"实例：有", nil, "service.instance.id", "present", "ok", "service.instance.id", "", "", ""},
		{"实例：在 K8s 里（有 Pod 名）不适用", func(s *apm.ServiceConformance) {
			s.ResourceKeys = withKeys(s.ResourceKeys, []string{"service.instance.id"})
		},
			"service.instance.id", "not_applicable", "not_applicable", "", "", "", "instance_in_k8s"},
		{"实例：不在 K8s 里也没有实例，缺", func(s *apm.ServiceConformance) {
			s.ResourceKeys = withKeys(s.ResourceKeys, []string{"service.instance.id", "k8s.pod.name", "k8s.namespace.name"})
		}, "service.instance.id", "missing", "missing", "", "service.instance.id", "runtime_by_instance", ""},
		{"K8s 落点：有", nil, "k8s", "present", "ok", "k8s.namespace.name,k8s.pod.name", "", "", ""},
		{"K8s 落点：少了 Pod 名", func(s *apm.ServiceConformance) { s.ResourceKeys = withKeys(s.ResourceKeys, []string{"k8s.pod.name"}) },
			"k8s", "missing", "missing", "k8s.namespace.name", "k8s.pod.name", "k8s_mapping,change_correlation,profiling", ""},
		{"K8s 落点：跑在外面的机器上，不适用", func(s *apm.ServiceConformance) {
			s.Namespace, s.ResourceKeys = "_outside.shop", withKeys(s.ResourceKeys, []string{"k8s.pod.name", "k8s.namespace.name"})
		}, "k8s", "not_applicable", "not_applicable", "", "", "", "outside_machine"},
		{"HTTP：现行名", nil, "http", "present", "ok", "-", "", "", ""},
		{"HTTP：旧名", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindServer, []string{"http.method", "http.status_code", "http.route", "http.target"})
			setKind(s, apm.SpanKindClient, []string{"http.method", "http.status_code", "http.url", "net.peer.name"})
		}, "http", "legacy", "legacy", "-", "http.request.method,http.response.status_code", "", ""},
		{"HTTP：收请求的段没有路由", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindServer, []string{"http.request.method", "http.response.status_code", "url.path"})
		}, "http", "missing", "missing", "-", "http.route", "endpoint_grouping", "route_folding"},
		{"HTTP：没有 HTTP 段，不适用", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindServer, []string{"rpc.system.name", "rpc.method"})
			setKind(s, apm.SpanKindClient, []string{"db.system.name"})
		}, "http", "not_applicable", "not_applicable", "", "", "", "no_http"},
		{"对端：有", nil, "peer", "present", "ok", "server.address", "", "", ""},
		{"对端：旧名", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindClient, []string{"http.request.method", "http.response.status_code", "net.peer.name"})
		}, "peer", "legacy", "legacy", "net.peer.name", "server.address", "", ""},
		{"对端：缺", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindClient, []string{"http.request.method", "http.response.status_code", "url.full"})
		}, "peer", "missing", "missing", "", "server.address", "call_graph,fault_chain", ""},
		{"对端：没有调用别人的段，不适用", func(s *apm.ServiceConformance) { dropKind(s, apm.SpanKindClient) }, "peer", "not_applicable", "not_applicable", "", "", "", "no_outgoing_calls"},
		{"RPC：现行名", nil, "rpc", "present", "ok", "rpc.method,rpc.status_code,rpc.system.name", "", "", ""},
		{"RPC：旧名", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindClient, []string{"rpc.system", "rpc.service", "rpc.method", "rpc.grpc.status_code", "server.address"})
		}, "rpc", "legacy", "legacy", "rpc.grpc.status_code,rpc.method,rpc.service,rpc.system", "rpc.method,rpc.status_code,rpc.system.name", "", ""},
		{"RPC：不适用", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindClient, []string{"http.request.method", "http.response.status_code", "server.address"})
		}, "rpc", "not_applicable", "not_applicable", "", "", "", "no_rpc"},
		{"数据库：现行名", nil, "db", "present", "ok", "db.namespace,db.query.text,db.system.name", "", "", ""},
		{"数据库：旧名", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindClient, []string{"db.system", "db.name", "db.statement", "server.address"})
		}, "db", "legacy", "legacy", "db.name,db.statement,db.system", "db.namespace,db.query.text,db.system.name", "", ""},
		{"数据库：没有语句也没有操作", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindClient, []string{"db.system.name", "db.namespace"})
		}, "db", "missing", "missing", "db.namespace,db.system.name", "db.query.text", "slow_queries", ""},
		{"数据库：没有数据库段，不适用", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindClient, []string{"http.request.method", "http.response.status_code", "server.address"})
		}, "db", "not_applicable", "not_applicable", "", "", "", "no_db_spans"},
		{"消息队列：报了，AtlHyper 还不画边", func(s *apm.ServiceConformance) {
			setKind(s, apm.SpanKindProducer, []string{"messaging.system", "messaging.destination.name"})
		}, "messaging", "present", "ok", "messaging.destination.name,messaging.system", "", "", "mq_not_drawn"},
		{"消息队列：不适用", nil, "messaging", "not_applicable", "not_applicable", "", "", "", "no_messaging"},
		{"异常：span 事件", nil, "exception", "span_event", "ok", "", "", "", ""},
		{"异常：日志记录", func(s *apm.ServiceConformance) { s.ExceptionEvents = 0 }, "exception", "log_record", "ok", "", "", "", ""},
		{"异常：只有状态", func(s *apm.ServiceConformance) { s.ExceptionEvents, s.LogExceptions = 0, 0 }, "exception", "status_only", "missing", "", "",
			"error_type,stacktrace,code_location", ""},
		{"异常：时间窗里没有出错，不适用", func(s *apm.ServiceConformance) { s.ErrorSpans, s.ExceptionEvents, s.LogExceptions = 0, 0, 0 }, "exception", "not_applicable",
			"not_applicable", "", "", "", "no_errors"},
		{"带 trace 的日志：有", nil, "logs", "present", "ok", "", "", "", ""},
		{"带 trace 的日志：日志不带 trace", func(s *apm.ServiceConformance) { s.LogsWithTrace, s.LogExceptions = 0, 0 }, "logs", "missing", "missing", "", "",
			"trace_logs,error_evidence", "no_trace_context"},
		{"带 trace 的日志：没有 OTLP 日志", func(s *apm.ServiceConformance) { s.Logs, s.LogsWithTrace, s.LogExceptions = 0, 0, 0 }, "logs", "missing", "missing", "", "",
			"trace_logs,error_evidence", "no_otlp_logs"},
		{"运行时：现行名", nil, "runtime", "present", "ok", "go.goroutine.count,go.memory.used", "", "", ""},
		{"运行时：只有连接池旧名", func(s *apm.ServiceConformance) {
			s.Metrics = []apm.ConformanceMetric{{Name: "db.client.connections.usage", Type: apm.MetricTypeSum}}
		}, "runtime", "legacy", "legacy", "db.client.connections.usage", "-", "", ""},
		{"运行时：类型不符（建成了 Gauge）", func(s *apm.ServiceConformance) {
			s.Metrics = []apm.ConformanceMetric{{Name: "go.goroutine.count", Type: apm.MetricTypeGauge}}
		}, "runtime", "type_mismatch", "missing", "go.goroutine.count", "", "runtime_card,pool_saturation", "type_mismatch"},
		{"运行时：缺", func(s *apm.ServiceConformance) { s.Metrics = nil }, "runtime", "missing", "missing", "", "", "runtime_card,pool_saturation", ""},
	}
}

// 判定表每一行：有 / 旧名 / 缺 / 不适用
func TestJudge_EachRow(t *testing.T) {
	for _, c := range eachRowCases() {
		t.Run(c.name, func(t *testing.T) {
			s := baseService()
			if c.mutate != nil {
				c.mutate(&s)
			}
			it := itemOf(t, Judge(&s), c.key)
			if it.State != c.state || it.Grade != c.grade {
				t.Errorf("状态 = %s/%s，want %s/%s", it.State, it.Grade, c.state, c.grade)
			}
			if c.seen != "-" && strings.Join(it.Seen, ",") != c.seen {
				t.Errorf("seen = %v，want %s", it.Seen, c.seen)
			}
			if c.wanted != "-" && strings.Join(it.Wanted, ",") != c.wanted {
				t.Errorf("wanted = %v，want %s", it.Wanted, c.wanted)
			}
			if c.affects != "-" && strings.Join(it.Affects, ",") != c.affects {
				t.Errorf("affects = %v，want %s", it.Affects, c.affects)
			}
			if c.note != "" {
				found := false
				for _, n := range it.Notes {
					found = found || n.Code == c.note
				}
				if !found {
					t.Errorf("缺说明 %s：%+v", c.note, it.Notes)
				}
			}
			if it.Seen == nil || it.Wanted == nil || it.Affects == nil || it.Notes == nil {
				t.Error("列表字段给空数组，不给 null")
			}
		})
	}
}

// 版本：与镜像标签相同的（采集器从镜像补的）标 source = collector，说明依据是 AtlHyper 自己的约定；其余 app
func TestJudge_VersionSource(t *testing.T) {
	s := baseService()
	if it := itemOf(t, Judge(&s), "service.version"); it.Source != "app" {
		t.Errorf("应用自报：source = %q", it.Source)
	}
	s.VersionFromImage = s.VersionSpans
	it := itemOf(t, Judge(&s), "service.version")
	if it.State != "present" || it.Source != "collector" {
		t.Fatalf("采集器补的版本：%+v", it)
	}
	if len(it.Notes) != 1 || it.Notes[0].Code != "version_from_image" || it.Notes[0].Basis != model.ConformanceBasisAtlHyper {
		t.Errorf("说明：%+v", it.Notes)
	}
}

// 收到了但不认识的：对照表外的旧名、不在约定里的属性、类型不对的指标；对照表里的旧名与约定里的其他名字不算
func TestJudge_Unrecognized(t *testing.T) {
	s := baseService()
	s.ResourceKeys = append(s.ResourceKeys, "cluster.name")
	setKind(&s, apm.SpanKindServer, []string{"http.request.method", "http.response.status_code", "http.route", "http.host", "userId", "http.method"})
	s.Metrics = append(s.Metrics, apm.ConformanceMetric{Name: "jvm.thread.count", Type: apm.MetricTypeGauge})
	r := Judge(&s)
	var got []string
	for _, n := range r.Unrecognized {
		got = append(got, n.Name+":"+n.Reason)
	}
	if strings.Join(got, ",") != "cluster.name:custom,http.host:deprecated,jvm.thread.count:type_mismatch,userId:custom" {
		t.Errorf("不认识的 = %v", got)
	}
}

// 汇总按等级数，与各项一致
func TestJudge_Summary(t *testing.T) {
	s := baseService()
	s.ResourceKeys = withKeys(s.ResourceKeys, []string{"deployment.environment.name", "service.version"}, "deployment.environment")
	s.VersionSpans = 0
	r := Judge(&s)
	want := model.ConformanceSummary{}
	for _, it := range r.Items {
		switch it.Grade {
		case model.ConformanceGradeOK:
			want.Present++
		case model.ConformanceGradeLegacy:
			want.Legacy++
		case model.ConformanceGradeMissing:
			want.Missing++
		case model.ConformanceGradeNotApplicable:
			want.NotApplicable++
		}
	}
	if r.Summary != want || want.Legacy != 1 || want.Missing != 1 {
		t.Errorf("汇总 = %+v，按各项数是 %+v", r.Summary, want)
	}
	if len(r.Items) != 15 {
		t.Errorf("检查项 %d 个", len(r.Items))
	}
}
