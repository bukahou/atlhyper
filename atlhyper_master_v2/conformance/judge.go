// Package conformance 接入体检的判定：Agent 自查带来的名字（属性键、指标名与类型）→ 每个检查项的状态、
// 缺了会失效的功能、收到了但不认识的名字。规则只在这个包里；约定名只经 model_v3/apm 的对照表取，⛔ 不另写名单。
//
// 每一项只给代码与参数（检查项 key、状态 state、受影响功能 affects、说明 notes），说法由页面按代码取。
package conformance

import (
	"sort"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/machine"
)

// Result 一个服务的判定：检查项、收到了但不认识的名字（全部，未按权限裁剪）与汇总
type Result struct {
	Items        []model.ConformanceItem
	Unrecognized []model.ConformanceName
	Summary      model.ConformanceSummary
}

// 检查项的分组
const (
	groupResource = "resource"
	groupSpans    = "spans"
	groupErrors   = "errors"
	groupLogs     = "logs"
	groupMetrics  = "metrics"
)

// 细的状态
const (
	statePresent       = "present"
	stateLegacy        = "legacy"
	stateMissing       = "missing"
	stateNotApplicable = "not_applicable"
	stateSpanEvent     = apm.ErrorSourceSpanEvent // 异常在哪：与错误的来源同一套代码
	stateLogRecord     = apm.ErrorSourceLogRecord
	stateStatusOnly    = "status_only"
	stateTypeMismatch  = "type_mismatch"
)

// 不认识的原因
const (
	reasonDeprecated   = "deprecated"
	reasonCustom       = "custom"
	reasonTypeMismatch = "type_mismatch"
)

// sdkDefaultServicePrefix SDK 没配服务名时的默认名（unknown_service:<进程名>）
const sdkDefaultServicePrefix = "unknown_service"

// keySet 一组名字
type keySet map[string]bool

func setOf(groups ...[]string) keySet {
	s := keySet{}
	for _, g := range groups {
		for _, k := range g {
			s[k] = true
		}
	}
	return s
}

// attrGrade 一个属性在这组名字里：现行名 ok、只有旧名 legacy、都没有 missing；seen 是收到的那几个
func (s keySet) attrGrade(a apm.SpanAttr) (grade string, seen []string) {
	for i, n := range a.Names() {
		if s[n] {
			seen = append(seen, n)
			if i == 0 {
				grade = model.ConformanceGradeOK
			} else if grade == "" {
				grade = model.ConformanceGradeLegacy
			}
		}
	}
	if grade == "" {
		grade = model.ConformanceGradeMissing
	}
	return grade, seen
}

func (s keySet) hasAny(attrs ...apm.SpanAttr) bool {
	for _, a := range attrs {
		for _, n := range a.Names() {
			if s[n] {
				return true
			}
		}
	}
	return false
}

// itemBuilder 攒一个检查项：几个子属性各自的等级合成一项（最差的那个），seen / wanted / affects 去重
type itemBuilder struct {
	item model.ConformanceItem
}

func newItem(key, group string) *itemBuilder {
	return &itemBuilder{item: model.ConformanceItem{Key: key, Group: group, Grade: model.ConformanceGradeOK,
		Seen: []string{}, Wanted: []string{}, Affects: []string{}, Notes: []model.ConformanceNote{}}}
}

var gradeRank = map[string]int{model.ConformanceGradeOK: 0, model.ConformanceGradeLegacy: 1, model.ConformanceGradeMissing: 2}

// sub 一个子属性：等级、收到的名字；不是 ok 时现行名进 wanted，缺时 affects 进受影响功能
func (b *itemBuilder) sub(a apm.SpanAttr, grade string, seen []string, affects ...string) {
	b.item.Seen = append(b.item.Seen, seen...)
	if grade != model.ConformanceGradeOK {
		b.item.Wanted = append(b.item.Wanted, a.Name)
	}
	if grade == model.ConformanceGradeMissing {
		b.item.Affects = append(b.item.Affects, affects...)
	}
	b.worse(grade)
}

func (b *itemBuilder) worse(grade string) {
	if gradeRank[grade] > gradeRank[b.item.Grade] {
		b.item.Grade = grade
	}
}

func (b *itemBuilder) note(code, basis string, params map[string]string) *itemBuilder {
	b.item.Notes = append(b.item.Notes, model.ConformanceNote{Code: code, Basis: basis, Params: params})
	return b
}

func (b *itemBuilder) notApplicable(reason string) model.ConformanceItem {
	b.item.State, b.item.Grade = stateNotApplicable, model.ConformanceGradeNotApplicable
	b.note(reason, model.ConformanceBasisSemconv, nil)
	return b.done()
}

// done 状态没另给时按等级（ok → present）；各列表去重排序
func (b *itemBuilder) done() model.ConformanceItem {
	if b.item.State == "" {
		b.item.State = map[string]string{model.ConformanceGradeOK: statePresent, model.ConformanceGradeLegacy: stateLegacy,
			model.ConformanceGradeMissing: stateMissing}[b.item.Grade]
	}
	b.item.Seen, b.item.Wanted, b.item.Affects = uniqSorted(b.item.Seen), uniqSorted(b.item.Wanted), uniqKeepOrder(b.item.Affects)
	return b.item
}

// Judge 一个服务的检查项（不带代码来源：代码来源一项只按资源属性判），见 JudgeWithCode
func Judge(sc *apm.ServiceConformance) Result { return JudgeWithCode(sc, nil) }

// JudgeWithCode 一个服务的检查项（顺序固定，与页面的表一致）、收到了但不认识的名字与汇总；code 是这个服务的代码来源（nil = 不知道）
func JudgeWithCode(sc *apm.ServiceConformance, code *model.ServiceCodeSource) Result {
	res := setOf(sc.ResourceKeys)
	server, client := setOf(sc.SpanKeys(apm.SpanKindServer)), setOf(sc.SpanKeys(apm.SpanKindClient))
	all := keySet{}
	for _, k := range sc.SpanKinds {
		for _, n := range k.Keys {
			all[n] = true
		}
	}
	calls := setOf(sc.SpanKeys(apm.SpanKindServer), sc.SpanKeys(apm.SpanKindClient))

	items := []model.ConformanceItem{
		judgeServiceName(sc),
		judgeResource(res, apm.ResAttrServiceNamespace, "same_name_split"),
		judgeResource(res, apm.ResAttrEnvironment, "environment_split"),
		judgeVersion(sc, res),
		judgeInstance(res),
		judgeK8s(res, machine.IsOutside(sc.Namespace)),
		judgeHTTP(server, calls),
		judgePeer(client),
		judgeRPC(calls),
		judgeDB(client),
		judgeMessaging(all),
		judgeException(sc),
		judgeLogs(sc),
	}
	runtime, mismatches := judgeRuntime(sc.Metrics)
	items = append(items, runtime, judgeCodeSource(res, code))

	out := Result{Items: items, Unrecognized: unrecognized(res, all, mismatches)}
	for _, it := range items {
		switch it.Grade {
		case model.ConformanceGradeOK:
			out.Summary.Present++
		case model.ConformanceGradeLegacy:
			out.Summary.Legacy++
		case model.ConformanceGradeMissing:
			out.Summary.Missing++
		default:
			out.Summary.NotApplicable++
		}
	}
	return out
}

func asSpanAttr(a apm.ResourceAttr) apm.SpanAttr { return a.SpanAttr }

// serviceNameAttr 服务名（ClickHouse 的 ServiceName 列；Agent 按列查，这里只用来给名字）
var serviceNameAttr = asSpanAttr(apm.ResAttrServiceName)

func judgeServiceName(sc *apm.ServiceConformance) model.ConformanceItem {
	b := newItem(serviceNameAttr.Name, groupResource)
	if sc.Name == "" || strings.HasPrefix(sc.Name, sdkDefaultServicePrefix) {
		b.sub(serviceNameAttr, model.ConformanceGradeMissing, nil, "per_service")
		b.note("sdk_default_name", model.ConformanceBasisSemconv, nil)
		return b.done()
	}
	b.sub(serviceNameAttr, model.ConformanceGradeOK, []string{serviceNameAttr.Name})
	return b.done()
}

// judgeResource 一个资源属性：现行名 / 旧名 / 缺
func judgeResource(res keySet, a apm.ResourceAttr, affects ...string) model.ConformanceItem {
	b := newItem(a.Name, groupResource)
	grade, seen := res.attrGrade(asSpanAttr(a))
	b.sub(asSpanAttr(a), grade, seen, affects...)
	if a.Name == apm.ResAttrServiceNamespace.Name && grade == model.ConformanceGradeMissing && res[apm.ResAttrK8sNamespace.Name] {
		b.note("namespace_fallback_k8s", model.ConformanceBasisAtlHyper, nil)
	}
	return b.done()
}

// judgeVersion 版本：与镜像标签相同的算采集器补的（AtlHyper 部署时采集器在应用没报时按镜像标签补）
func judgeVersion(sc *apm.ServiceConformance, res keySet) model.ConformanceItem {
	a := asSpanAttr(apm.ResAttrServiceVersion)
	b := newItem(a.Name, groupResource)
	grade, seen := res.attrGrade(a)
	b.sub(a, grade, seen, "release_compare", "code_changes", "regression_origin")
	if grade == model.ConformanceGradeOK {
		b.item.Source = "app"
		if sc.VersionFromImage > 0 {
			b.item.Source = "collector"
			b.note("version_from_image", model.ConformanceBasisAtlHyper, nil)
		}
	}
	return b.done()
}

// judgeInstance 实例：在 K8s 里（有 Pod 名）时按 Pod 分，不需要它
func judgeInstance(res keySet) model.ConformanceItem {
	a := asSpanAttr(apm.ResAttrServiceInstance)
	b := newItem(a.Name, groupResource)
	grade, seen := res.attrGrade(a)
	if grade != model.ConformanceGradeOK && res[apm.ResAttrK8sPod.Name] {
		b.item.State, b.item.Grade = stateNotApplicable, model.ConformanceGradeNotApplicable
		b.note("instance_in_k8s", model.ConformanceBasisAtlHyper, nil)
		return b.done()
	}
	b.sub(a, grade, seen, "runtime_by_instance")
	return b.done()
}

// judgeK8s K8s 落点：命名空间与 Pod 名都要有；跑在外面的机器上的没有这回事
func judgeK8s(res keySet, outside bool) model.ConformanceItem {
	b := newItem("k8s", groupResource)
	if outside {
		return b.notApplicable("outside_machine")
	}
	for _, a := range []apm.ResourceAttr{apm.ResAttrK8sNamespace, apm.ResAttrK8sPod} {
		grade, seen := res.attrGrade(asSpanAttr(a))
		b.sub(asSpanAttr(a), grade, seen, "k8s_mapping", "change_correlation", "profiling")
	}
	return b.done()
}

// httpAttrs 认出「这是 HTTP 的段」的属性
var httpAttrs = []apm.SpanAttr{apm.AttrHTTPMethod, apm.AttrHTTPStatus, apm.AttrHTTPRoute, apm.AttrURLFull, apm.AttrURLPath, apm.AttrURLTemplate}

// judgeHTTP 方法、状态码（收请求与调用两侧），收请求一侧的路由
func judgeHTTP(server, calls keySet) model.ConformanceItem {
	b := newItem("http", groupSpans)
	if !calls.hasAny(httpAttrs...) {
		return b.notApplicable("no_http")
	}
	grade, seen := calls.attrGrade(apm.AttrHTTPMethod)
	b.sub(apm.AttrHTTPMethod, grade, seen, "endpoint_stats")
	grade, seen = calls.attrGrade(apm.AttrHTTPStatus)
	b.sub(apm.AttrHTTPStatus, grade, seen, "error_class")
	if server.hasAny(httpAttrs...) {
		grade, seen = server.attrGrade(apm.AttrHTTPRoute)
		b.sub(apm.AttrHTTPRoute, grade, seen, "endpoint_grouping")
		if grade == model.ConformanceGradeMissing {
			b.note("route_folding", model.ConformanceBasisAtlHyper, nil)
		}
	}
	for _, a := range []apm.SpanAttr{apm.AttrURLFull, apm.AttrURLPath, apm.AttrURLTemplate} {
		_, s := calls.attrGrade(a)
		b.item.Seen = append(b.item.Seen, s...)
	}
	return b.done()
}

// rpcAttrs 认出「这是远程调用的段」的属性
var rpcAttrs = []apm.SpanAttr{apm.AttrRPCSystem, apm.AttrRPCMethod, apm.AttrRPCService}

// judgePeer 调用别人的段写了调的是谁：peer.service 或 server.address（旧名 net.peer.name）。只调数据库的段由数据库一项管
func judgePeer(client keySet) model.ConformanceItem {
	b := newItem("peer", groupSpans)
	if !client.hasAny(httpAttrs...) && !client.hasAny(rpcAttrs...) {
		return b.notApplicable("no_outgoing_calls")
	}
	if client[apm.AttrPeerService.Name] {
		b.sub(apm.AttrPeerService, model.ConformanceGradeOK, []string{apm.AttrPeerService.Name})
		_, seen := client.attrGrade(apm.AttrServerAddress)
		b.item.Seen = append(b.item.Seen, seen...)
		return b.done()
	}
	grade, seen := client.attrGrade(apm.AttrServerAddress)
	b.sub(apm.AttrServerAddress, grade, seen, "call_graph", "fault_chain")
	return b.done()
}

// judgeRPC 系统、方法（旧约定 rpc.service + rpc.method 算旧名）、状态码
func judgeRPC(calls keySet) model.ConformanceItem {
	b := newItem("rpc", groupSpans)
	if !calls.hasAny(rpcAttrs...) {
		return b.notApplicable("no_rpc")
	}
	grade, seen := calls.attrGrade(apm.AttrRPCSystem)
	b.sub(apm.AttrRPCSystem, grade, seen, "operation_name", "call_graph")
	grade, seen = calls.attrGrade(apm.AttrRPCMethod)
	if calls[apm.AttrRPCService.Name] {
		seen = append(seen, apm.AttrRPCService.Name)
		if grade == model.ConformanceGradeOK {
			grade = model.ConformanceGradeLegacy
		}
	}
	b.sub(apm.AttrRPCMethod, grade, seen, "operation_name")
	statusGrade, statusSeen := calls.attrGrade(apm.AttrRPCStatus)
	if statusGrade == model.ConformanceGradeMissing {
		for _, legacy := range []apm.SpanAttr{apm.AttrGRPCStatus, apm.AttrConnectRPCErrorCode} {
			if calls[legacy.Name] {
				statusGrade = model.ConformanceGradeLegacy
				statusSeen = append(statusSeen, legacy.Name)
			}
		}
	}
	b.sub(apm.AttrRPCStatus, statusGrade, statusSeen, "error_class")
	return b.done()
}

// judgeDB 数据库客户端段：系统、库名、语句（没有语句时有操作名也算）
func judgeDB(client keySet) model.ConformanceItem {
	b := newItem("db", groupSpans)
	if !client.hasAny(apm.AttrDBSystem) {
		return b.notApplicable("no_db_spans")
	}
	grade, seen := client.attrGrade(apm.AttrDBSystem)
	b.sub(apm.AttrDBSystem, grade, seen)
	grade, seen = client.attrGrade(apm.AttrDBNamespace)
	b.sub(apm.AttrDBNamespace, grade, seen, "db_node")
	qGrade, qSeen := client.attrGrade(apm.AttrDBQueryText)
	if opGrade, opSeen := client.attrGrade(apm.AttrDBOperation); gradeRank[opGrade] < gradeRank[qGrade] {
		b.sub(apm.AttrDBOperation, opGrade, opSeen)
		b.item.Seen = append(b.item.Seen, qSeen...)
		return b.done()
	}
	b.sub(apm.AttrDBQueryText, qGrade, qSeen, "slow_queries")
	return b.done()
}

// judgeMessaging 消息队列：认出来就记，AtlHyper 还不画消息队列的边
func judgeMessaging(all keySet) model.ConformanceItem {
	b := newItem("messaging", groupSpans)
	if !all[apm.AttrMessagingSystem.Name] {
		return b.notApplicable("no_messaging")
	}
	for _, a := range []apm.SpanAttr{apm.AttrMessagingSystem, apm.AttrMessagingDestination} {
		if all[a.Name] {
			b.item.Seen = append(b.item.Seen, a.Name)
		}
	}
	b.note("mq_not_drawn", model.ConformanceBasisAtlHyper, nil)
	return b.done()
}

// judgeException 异常在哪：span 事件 > 同一段的日志记录 > 只有状态；时间窗里没出错时不适用
func judgeException(sc *apm.ServiceConformance) model.ConformanceItem {
	b := newItem("exception", groupErrors)
	switch {
	case sc.ExceptionEvents > 0:
		b.item.State = stateSpanEvent
	case sc.LogExceptions > 0:
		b.item.State = stateLogRecord
	case sc.ErrorSpans > 0:
		b.item.State, b.item.Grade = stateStatusOnly, model.ConformanceGradeMissing
		b.item.Affects = []string{"error_type", "stacktrace", "code_location"}
	default:
		return b.notApplicable("no_errors")
	}
	return b.done()
}

// judgeLogs 带 trace 的 OTLP 日志
func judgeLogs(sc *apm.ServiceConformance) model.ConformanceItem {
	b := newItem("logs", groupLogs)
	if sc.LogsWithTrace > 0 {
		return b.done()
	}
	b.item.Grade = model.ConformanceGradeMissing
	b.item.Affects = []string{"trace_logs", "error_evidence"}
	if sc.Logs == 0 {
		b.note("no_otlp_logs", model.ConformanceBasisSemconv, nil)
	} else {
		b.note("no_trace_context", model.ConformanceBasisSemconv, nil)
	}
	return b.done()
}

// runtimeSources 运行时对照表里的指标与它该在的表
func runtimeSources() map[string]struct {
	typ    string
	legacy bool
} {
	out := map[string]struct {
		typ    string
		legacy bool
	}{}
	add := func(srcs []apm.RuntimeSource, typ string) {
		for _, s := range srcs {
			out[s.Name] = struct {
				typ    string
				legacy bool
			}{typ, s.Legacy}
		}
	}
	add(apm.RuntimeSumSources, apm.MetricTypeSum)
	add(apm.RuntimeHistogramSources, apm.MetricTypeHistogram)
	return out
}

// judgeRuntime 运行时指标：对照表里的名字在该在的表里（现行名 ok、只有旧名 legacy）；名字对、表不对的是类型不符（按约定读，不认）
func judgeRuntime(metrics []apm.ConformanceMetric) (model.ConformanceItem, []apm.ConformanceMetric) {
	b := newItem("runtime", groupMetrics)
	sources := runtimeSources()
	var current, legacy []string
	var mismatches []apm.ConformanceMetric
	for _, m := range metrics {
		src, ok := sources[m.Name]
		switch {
		case !ok:
		case src.typ != m.Type:
			mismatches = append(mismatches, m)
		case src.legacy:
			legacy = append(legacy, m.Name)
		default:
			current = append(current, m.Name)
		}
	}
	for _, m := range mismatches {
		b.note("type_mismatch", model.ConformanceBasisSemconv, map[string]string{"name": m.Name, "type": m.Type, "want": sources[m.Name].typ})
	}
	b.item.Seen = append(append(append(b.item.Seen, current...), legacy...), namesOf(mismatches)...)
	switch {
	case len(current) > 0:
	case len(legacy) > 0:
		b.item.Grade = model.ConformanceGradeLegacy
	case len(mismatches) > 0:
		b.item.State, b.item.Grade = stateTypeMismatch, model.ConformanceGradeMissing
		b.item.Affects = []string{"runtime_card", "pool_saturation"}
	default:
		b.item.Grade = model.ConformanceGradeMissing
		b.item.Affects = []string{"runtime_card", "pool_saturation"}
	}
	return b.done(), mismatches
}

func namesOf(ms []apm.ConformanceMetric) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.Name
	}
	return out
}

// knownNames 对照表里的全部名字（现行名与旧名）与异常属性：这些都认得
func knownNames() keySet {
	s := keySet{}
	for _, a := range apm.SpanAttrs() {
		for _, n := range a.Names() {
			s[n] = true
		}
	}
	for _, a := range apm.ResourceAttrs() {
		for _, n := range a.Names() {
			s[n] = true
		}
	}
	return s
}

var (
	known      = knownNames()
	deprecated = setOf(apm.DeprecatedAttrNames)
	namespaces = setOf(apm.SemconvNamespaces)
)

// unrecognized 资源属性与段属性里对照表外的旧名、不在约定命名空间里的名字，加上类型不对的指标；按名字排
func unrecognized(res, spans keySet, mismatches []apm.ConformanceMetric) []model.ConformanceName {
	out := []model.ConformanceName{}
	seen := keySet{}
	for _, set := range []keySet{res, spans} {
		for n := range set {
			if seen[n] || known[n] {
				continue
			}
			seen[n] = true
			switch {
			case deprecated[n]:
				out = append(out, model.ConformanceName{Name: n, Reason: reasonDeprecated})
			case !namespaces[apm.AttrNamespaceOf(n)]:
				out = append(out, model.ConformanceName{Name: n, Reason: reasonCustom})
			}
		}
	}
	for _, m := range mismatches {
		out = append(out, model.ConformanceName{Name: m.Name, Reason: reasonTypeMismatch})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Reason < out[j].Reason
	})
	return out
}

func uniqSorted(in []string) []string {
	s := setOf(in)
	out := make([]string, 0, len(s))
	for k := range s {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func uniqKeepOrder(in []string) []string {
	out := make([]string, 0, len(in))
	seen := keySet{}
	for _, k := range in {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}
