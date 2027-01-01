package agentsdk

import (
	"encoding"
	"encoding/json"
	"flag"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_master/shared/goldenfile"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
	"AtlHyper/model_v3/probe"
)

var updateWireFields = flag.Bool("update-wire-fields", false, "按现在的代码重写 testdata 里的 snapshot_fields.golden、command_fields.golden")

const rewriteWireFields = "go test . -run TestWireFields -update-wire-fields"

// 站点送给主控的整份快照：每个 JSON 字段的路径与类型与对照文件逐行相同。
// 两边不是同时换版的：删字段、改名、改类型，另一边还是旧的那一版时就读不到了，要在差异里看得见
func TestWireFields_SnapshotSameAsRecorded(t *testing.T) {
	t.Parallel()
	lines := jsonFields("snapshot", reflect.TypeFor[cluster.ClusterSnapshot]())
	if len(lines) < 500 {
		t.Fatalf("只列出 %d 行，列的办法可能失效了", len(lines))
	}
	goldenfile.Check(t, "testdata/snapshot_fields.golden", strings.Join(lines, "\n"), *updateWireFields, rewriteWireFields)
}

// 快照以外两边来往的：心跳、取指令、指令的参数、回报结果与各种查询的结果、探测配置、转交外面机器的数据
func TestWireFields_CommandSameAsRecorded(t *testing.T) {
	t.Parallel()
	var lines []string
	add := func(root string, typ reflect.Type) { lines = append(lines, jsonFields(root, typ)...) }

	// 站点 → 主控
	add("heartbeat", reflect.TypeFor[agent.HeartbeatRequest]())
	add("result", reflect.TypeFor[command.Result]())
	add("machineReceipts", reflect.TypeFor[agentproto.MachineReceipts]())
	// 主控 → 站点
	add("heartbeat 的回应", reflect.TypeFor[HeartbeatResponse]())
	add("result 的回应", reflect.TypeFor[ResultResponse]())
	add("commands", reflect.TypeFor[agentproto.CommandResponse]())
	add("rejection", reflect.TypeFor[agentproto.Rejection]())
	add("probeTargets", reflect.TypeFor[probe.TargetsResponse]())
	add("machineBatches", reflect.TypeFor[agentproto.MachineBatches]())

	for action, typ := range commandParams {
		add("commands.command.params（"+action+"）", typ)
	}
	outputs := commandOutputs(t)
	for action, typ := range outputs {
		add("result.output（"+action+"）", typ)
	}
	slices.Sort(lines)
	goldenfile.Check(t, "testdata/command_fields.golden", strings.Join(lines, "\n"), *updateWireFields, rewriteWireFields)
}

// commandParams 带参数的指令各带什么；没列的（重启、删除、封锁节点、读 ConfigMap 与 Secret）不带参数。
// dynamic 的参数两边各写各的，没有共用的结构，这里列不出来
var commandParams = map[string]reflect.Type{
	command.ActionScale:            reflect.TypeFor[command.ScaleParams](),
	command.ActionUpdateImage:      reflect.TypeFor[command.UpdateImageParams](),
	command.ActionSetResources:     reflect.TypeFor[command.SetResourcesParams](),
	command.ActionGetLogs:          reflect.TypeFor[command.GetLogsParams](),
	command.ActionQueryTraces:      reflect.TypeFor[command.QueryTracesParams](),
	command.ActionQueryTraceDetail: reflect.TypeFor[command.QueryTraceDetailParams](),
	command.ActionQueryLogs:        reflect.TypeFor[command.QueryLogsParams](),
	command.ActionQueryMachineLogs: reflect.TypeFor[command.QueryMachineLogsParams](),
	command.ActionQueryMetrics:     reflect.TypeFor[command.QueryMetricsParams](),
	command.ActionQueryProbes:      reflect.TypeFor[command.QueryProbesParams](),
	command.ActionCaptureProfile:   reflect.TypeFor[command.CaptureProfileParams](),
	command.ActionCheckConformance: reflect.TypeFor[command.CheckConformanceParams](),
}

// commandOutputs 各种查询的结果（result.output 那一段字符串里的 JSON）：站点把这些方法返回的原样编码，
// 类型从方法的签名上取，签名换了这里跟着换。键是 动作/子动作
func commandOutputs(t *testing.T) map[string]reflect.Type {
	t.Helper()
	out := map[string]reflect.Type{
		command.ActionGetConfigMap:                                  reflect.TypeFor[map[string]string](),
		command.ActionGetSecret:                                     reflect.TypeFor[map[string]string](),
		command.ActionQueryLogs + "，来源是 AI":                         reflect.TypeFor[command.AILogResult](),
		command.ActionQueryMetrics + "/" + command.MetricsHourStats: reflect.TypeFor[history.HourStats](),
		command.ActionCheckConformance:                              reflect.TypeFor[*apm.ConformanceReport](),
	}
	returns := func(repo reflect.Type, action string, methods map[string]string) {
		for sub, method := range methods {
			m, ok := repo.MethodByName(method)
			if !ok {
				t.Fatalf("%s 没有 %s 这个方法", repo.Name(), method)
			}
			key := action
			if sub != "" {
				key += "/" + sub
			}
			if _, taken := out[key]; taken {
				t.Fatalf("%s 列了两次", key)
			}
			out[key] = m.Type.Out(0)
		}
	}
	returns(reflect.TypeFor[repository.TraceQueryRepository](), command.ActionQueryTraces, map[string]string{
		command.TraceListTraces: "ListTraces", command.TraceListServices: "ListServices", command.TraceCorrelations: "GetTraceCorrelations",
		command.TraceRequestBreakdown: "GetRequestBreakdown", command.TraceTopology: "GetTopology", command.TraceListOperations: "ListOperations",
		command.TraceOperationLatency: "OperationLatency", command.TraceOperationRequests: "OperationRequests", command.TraceHTTPStats: "GetHTTPStats",
		command.TraceDBStats: "GetDBStats", command.TraceErrorGroups: "GetErrorGroups", command.TraceServiceSeries: "GetServiceTimeSeries",
		command.TraceEdgeSeries: "GetEdgeSeries", command.TraceServicesSeries: "ListServicesTimeSeries",
	})
	returns(reflect.TypeFor[repository.TraceQueryRepository](), command.ActionQueryTraceDetail, map[string]string{"": "GetTraceDetail"})
	returns(reflect.TypeFor[repository.GenAIQueryRepository](), command.ActionQueryTraces, map[string]string{
		command.TraceGenAIUses: "DailyUsage", command.TraceGenAICalls: "ListCalls", command.TraceGenAICall: "GetCall", command.TraceGenAIContent: "GetCall",
	})
	returns(reflect.TypeFor[repository.HourStatsRepository](), command.ActionQueryTraces, map[string]string{command.TraceHourStats: "TraceHours"})
	returns(reflect.TypeFor[repository.HourStatsRepository](), command.ActionQueryLogs, map[string]string{command.LogsHourStats: "LogHours"})
	returns(reflect.TypeFor[repository.LogQueryRepository](), command.ActionQueryLogs, map[string]string{command.LogsList: "QueryLogs", command.LogsHistogram: "QueryHistogram"})
	returns(reflect.TypeFor[repository.MachineLogRepository](), command.ActionQueryMachineLogs, map[string]string{"": "QueryMachineLogs"})
	returns(reflect.TypeFor[repository.MetricsQueryRepository](), command.ActionQueryMetrics, map[string]string{
		command.MetricsSummary: "GetMetricsSummary", command.MetricsListAll: "ListAllNodeMetrics", command.MetricsGetNode: "GetNodeMetrics",
		command.MetricsGetSeries: "GetNodeMetricsSeries", command.MetricsGetHistory: "GetNodeMetricsHistory", command.MetricsProgramUsage: "ProgramUsage",
		command.MetricsNodeDiskFullest: "GetNodeDiskFullestHistory",
	})
	returns(reflect.TypeFor[repository.CapacityQueryRepository](), command.ActionQueryMetrics, map[string]string{
		command.MetricsCapacityDaily: "CapacityDaily", command.MetricsCapacityUsage: "CapacityUsage", command.MetricsVolumeSeries: "VolumeSeries",
	})
	returns(reflect.TypeFor[repository.MiddlewareHistoryRepository](), command.ActionQueryMetrics, map[string]string{command.MetricsMiddlewareHistory: "MiddlewareHistory"})
	returns(reflect.TypeFor[repository.RuntimeQueryRepository](), command.ActionQueryMetrics, map[string]string{command.MetricsGetRuntime: "GetRuntime"})
	returns(reflect.TypeFor[repository.PodSeriesQueryRepository](), command.ActionQueryMetrics, map[string]string{
		command.MetricsGetPodSeries: "PodSeries", command.MetricsGetWorkloadSeries: "WorkloadSeries",
	})
	returns(reflect.TypeFor[repository.IngressSeriesQueryRepository](), command.ActionQueryMetrics, map[string]string{command.MetricsIngressSeries: "IngressSeries"})
	returns(reflect.TypeFor[repository.ProbeQueryRepository](), command.ActionQueryProbes, map[string]string{
		command.ProbesLatest: "Latest", command.ProbesBars: "Buckets", command.ProbesSeries: "Buckets", command.ProbesLastFailure: "LastFailure", command.ProbesFirstOpened: "FirstOpened",
	})
	return out
}

// jsonFields typ 编成 JSON 有哪些字段，一行一个：「路径: 类型」，排好序。列表写 []，键不固定的对象写 {}，
// 可以是 null 的在类型后面写「?」，空的时候不带的写「（空则不带）」。不写 Go 的类型名：改类型名、搬包不影响送的东西
func jsonFields(root string, typ reflect.Type) []string {
	found := map[string]string{}
	walkJSON(root, typ, "", nil, func(path, kind string) { found[path] = kind })
	out := make([]string, 0, len(found))
	for path, kind := range found {
		out = append(out, path+": "+kind)
	}
	slices.Sort(out)
	return out
}

var (
	timeType      = reflect.TypeFor[time.Time]()
	marshalerType = reflect.TypeFor[json.Marshaler]()
	textType      = reflect.TypeFor[encoding.TextMarshaler]()
)

// walkJSON note 记一个值（与对象自己）；inside 是外面几层的类型，套着自己的只写到第二次出现为止
func walkJSON(path string, typ reflect.Type, suffix string, inside []reflect.Type, note func(path, kind string)) {
	for typ.Kind() == reflect.Pointer {
		typ, suffix = typ.Elem(), "?"+strings.TrimPrefix(suffix, "?")
	}
	pointer := reflect.PointerTo(typ)
	switch {
	case typ == timeType:
		note(path, "时刻"+suffix)
		return
	case typ.Implements(marshalerType) || pointer.Implements(marshalerType):
		note(path, "自己编码的 "+typ.Kind().String()+suffix)
		return
	case typ.Implements(textType) || pointer.Implements(textType):
		note(path, "字符串（自己编码的）"+suffix)
		return
	}
	switch typ.Kind() {
	case reflect.Slice, reflect.Array:
		if typ.Elem().Kind() == reflect.Uint8 && typ.Kind() == reflect.Slice {
			note(path, "字符串（base64）"+suffix)
			return
		}
		walkJSON(path+"[]", typ.Elem(), suffix, inside, note)
	case reflect.Map:
		walkJSON(path+"{}", typ.Elem(), suffix, inside, note)
	case reflect.Struct:
		note(path, "对象"+suffix)
		if slices.Contains(inside, typ) {
			note(path, "对象"+suffix+"（与外面套着它的那一层一样）")
			return
		}
		inside = append(slices.Clone(inside), typ)
		for _, f := range jsonStructFields(typ) {
			walkJSON(path+"."+f.name, f.typ, f.suffix, inside, note)
		}
	case reflect.Interface:
		note(path, "任意"+suffix)
	case reflect.String:
		note(path, "字符串"+suffix)
	case reflect.Bool:
		note(path, "布尔"+suffix)
	case reflect.Float32, reflect.Float64:
		note(path, "小数"+suffix)
	default:
		note(path, typ.Kind().String()+suffix)
	}
}

type jsonField struct {
	name, suffix string
	typ          reflect.Type
}

// jsonStructFields 与 encoding/json 一样挑字段：不导出的、写着 "-" 的不算；没写名字的内嵌结构把它的字段提上来，
// 名字相同时外面那一层的算数
func jsonStructFields(typ reflect.Type) []jsonField {
	var own, lifted []jsonField
	for i := range typ.NumField() {
		f := typ.Field(i)
		tag := f.Tag.Get("json")
		name, options, _ := strings.Cut(tag, ",")
		if tag == "-" || !f.IsExported() && !f.Anonymous {
			continue
		}
		if embedded := f.Type; f.Anonymous && name == "" {
			if embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct {
				lifted = append(lifted, jsonStructFields(embedded)...)
				continue
			}
		}
		if name == "" {
			name = f.Name
		}
		suffix := ""
		for option := range strings.SplitSeq(options, ",") {
			switch option {
			case "omitempty", "omitzero":
				suffix = "（空则不带）"
			case "string":
				suffix = "（写成字符串）" + suffix
			}
		}
		own = append(own, jsonField{name, suffix, f.Type})
	}
	for _, f := range lifted {
		if !slices.ContainsFunc(own, func(o jsonField) bool { return o.name == f.name }) {
			own = append(own, f)
		}
	}
	return own
}

func TestJSONFields(t *testing.T) {
	type Base struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	type node struct {
		Base
		Name     string            `json:"name,omitempty"`
		Hidden   string            `json:"-"`
		private  string            // 不导出的不列
		At       *time.Time        `json:"at"`
		Took     time.Duration     `json:"took"`
		Raw      []byte            `json:"raw"`
		Labels   map[string]string `json:"labels,omitempty"`
		Children []node            `json:"children"`
		Band     history.Band      `json:"band,omitzero"`
		Free     any               `json:"free"`
		NoTag    float64
	}
	want := []string{
		"x.NoTag: 小数", "x.at: 时刻?", "x.band: 自己编码的 struct（空则不带）", "x.children[]: 对象（与外面套着它的那一层一样）", "x.free: 任意", "x.id: 字符串",
		"x.labels{}: 字符串（空则不带）", "x.name: 字符串（空则不带）", "x.raw: 字符串（base64）", "x.took: int64", "x: 对象",
	}
	if got := jsonFields("x", reflect.TypeFor[node]()); !slices.Equal(got, want) {
		t.Errorf("列出来的：\n%s", strings.Join(got, "\n"))
	}
	// 与真的编出来的对一遍：列出来的最外一层就是编出来的那些键
	raw, err := json.Marshal(node{Name: "a", Labels: map[string]string{"a": "b"}, Band: history.Band{N: 1}})
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	if len(keys) != len(want)-1 {
		t.Errorf("编出来 %d 个键，列出来 %d 个：%s", len(keys), len(want)-1, raw)
	}
	_ = node{}.private
}
