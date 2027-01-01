package chain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/probe"
	"AtlHyper/model_v3/slo"
)

func secCodes(sec model.EvidenceSection) []string {
	out := []string{}
	for _, it := range sec.Items {
		out = append(out, it.Text.Code)
	}
	for _, r := range sec.Rows {
		out = append(out, r.Label.Code)
	}
	return out
}

func eq(a []string, b ...string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// 外部一环四节：最近几次（第一条是这段时间的汇总）、域名解析、证书、耗时分段
func TestExternalSections(t *testing.T) {
	ev := &model.ProbeHostEvidence{Host: "shop.example.com",
		Attempts: []model.ProbeAttemptView{
			{At: "2026-11-30T05:10:00Z", OK: false, ErrorType: probe.ErrorDNS},
			{At: "2026-11-30T05:09:30Z", OK: false, StatusCode: 503},
			{At: "2026-11-30T05:09:00Z", OK: true, StatusCode: 200},
		},
		Last: &model.ProbeLast{PhasesMs: probe.Phases{DNS: 12, Connect: 3, TLS: 20, TTFB: 90}, TotalMs: 125},
		Cert: &model.ProbeCert{NotAfter: "2026-12-05T00:00:00Z", DaysLeft: 5, Expiring: true},
	}
	secs := ExternalSections(ev, nil, ProbeWindow{Known: true, Count: 40, Failed: 3})
	if len(secs) != 4 {
		t.Fatalf("四节：%+v", secs)
	}
	if !eq(secCodes(secs[0]), phrases.CodeEvidenceProbeWindow, phrases.CodeEvidenceProbeError, phrases.CodeEvidenceProbeBadStatus, phrases.CodeEvidenceProbeOK) ||
		secs[0].Items[0].Text.Params["failed"] != int64(3) || secs[0].Items[0].Tone != model.ToneCrit || secs[0].Items[1].Text.Params["errorType"] != probe.ErrorDNS {
		t.Errorf("最近几次：%+v", secs[0].Items)
	}
	if it := secs[1].Items[0]; it.Text.Code != phrases.CodeEvidenceDNSFailed || it.Text.Params["count"] != 1 || it.Text.Params["total"] != 3 || it.Tone != model.ToneCrit {
		t.Errorf("域名解析：%+v", it)
	}
	if it := secs[2].Items[0]; it.Text.Code != phrases.CodeEvidenceCertDays || it.Text.Params["days"] != 5 || it.Tone != model.ToneWarn {
		t.Errorf("证书：%+v", it)
	}
	if !eq(secCodes(secs[3]), phrases.CodeKVPhaseDNS, phrases.CodeKVPhaseConnect, phrases.CodeKVPhaseTLS, phrases.CodeKVPhaseTTFB, phrases.CodeKVPhaseTotal) || *secs[3].Rows[4].Value != 125 || secs[3].Rows[4].Unit != "ms" {
		t.Errorf("耗时分段：%+v", secs[3].Rows)
	}

	ok := ExternalSections(&model.ProbeHostEvidence{Attempts: []model.ProbeAttemptView{{OK: true, StatusCode: 200}}, Last: &model.ProbeLast{PhasesMs: probe.Phases{DNS: 8}}}, nil, ProbeWindow{})
	if it := ok[1].Items[0]; it.Text.Code != phrases.CodeEvidenceDNSOK || it.Text.Params["dnsMs"] != 8.0 {
		t.Errorf("解析正常：%+v", it)
	}
	plain := ExternalSections(&model.ProbeHostEvidence{Host: "shop.example.com", Last: &model.ProbeLast{Scheme: probe.SchemeHTTP}}, nil, ProbeWindow{})
	if it := plain[2].Items[0]; it.Text.Code != phrases.CodeEvidenceCertPlainHTTP || it.Tone != model.ToneOK {
		t.Errorf("只有 http 的入口没有证书：%+v", it)
	}
	if it := ok[2].Items[0]; it.Text.Code != phrases.CodeEvidenceCertNone {
		t.Errorf("没拿到证书：%+v", it)
	}

	failed := ExternalSections(nil, errors.New("agent down"), ProbeWindow{})
	if len(failed) != 1 || failed[0].Items[0].Text.Code != phrases.CodeEvidenceQueryFailed {
		t.Errorf("读不到时一节写查询出错：%+v", failed)
	}
}

// 有回应但不知道好不好的：不标红、写明哪个地址回了什么；为什么一栏只排除「连不上」，不说打得开
func TestExternal_Unverified(t *testing.T) {
	ev := &model.ProbeHostEvidence{Attempts: []model.ProbeAttemptView{{Path: "/", Unverified: true, StatusCode: 404}}}
	win := ProbeWindow{Known: true, Count: 40, Unverified: 40}
	items := ExternalSections(ev, nil, win)[0].Items
	if items[0].Text.Code != phrases.CodeEvidenceProbeWindowUnverified || items[0].Text.Params["unverified"] != int64(40) || items[0].Tone != model.ToneOK {
		t.Errorf("这段时间的汇总：%+v", items[0])
	}
	if items[1].Text.Code != phrases.CodeEvidenceProbeUnverified || items[1].Text.Params["path"] != "/" || items[1].Text.Params["status"] != 404 || items[1].Tone != model.ToneOK {
		t.Errorf("最近一次：%+v", items[1])
	}
	if w := ExternalWhy(&model.ChainLane{}, win); w.Phrase.Code != phrases.CodeWhyExternalUnverified || w.Phrase.Params["count"] != int64(40) {
		t.Errorf("为什么：%+v", w)
	}
}

// 外部的「为什么」：有起点照链上的规则；一直打得开 → 排除外部；没有探测结果 → 判断不了
func TestExternalWhy(t *testing.T) {
	l := laneOf("external", "", "shop.example.com", model.ChainRoleContext)
	if w := ExternalWhy(l, ProbeWindow{Known: true, Count: 40}); w == nil || w.Phrase.Code != phrases.CodeWhyExternalOK || w.Phrase.Params["count"] != int64(40) || w.Tone != model.ToneOK {
		t.Errorf("一直打得开：%+v", w)
	}
	if w := ExternalWhy(l, ProbeWindow{Known: true}); w == nil || w.Phrase.Code != phrases.CodeWhyExternalNone {
		t.Errorf("没有探测结果：%+v", w)
	}
	d := 60
	l.Role, l.OnsetIndex, l.DelayFromRootSeconds = model.ChainRolePropagated, new(int), &d
	if w := ExternalWhy(l, ProbeWindow{Known: true, Count: 40, Failed: 2}); w == nil || w.Phrase.Code != phrases.CodeWhyPropagated {
		t.Errorf("有起点按链上的规则：%+v", w)
	}
}

// 入口两节：状态分布按请求占比；出错的接口按这个服务在链路里的名字筛、只给比例
func TestIngressSections(t *testing.T) {
	ing := &slo.IngressSLO{ServiceKey: "shop-web-80@kubernetes", TotalRequests: 200, StatusCodes: []slo.StatusCodeCount{{Code: "5xx", Count: 10}, {Code: "2xx", Count: 190}}}
	ops := []apm.OperationStats{
		{ServiceName: "web-dev", OperationName: "GET /a", SpanCount: 100, ErrorCount: 6},
		{ServiceName: "web-dev", OperationName: "POST /b", SpanCount: 10, ErrorCount: 2},
		{ServiceName: "web-dev", OperationName: "GET /ok", SpanCount: 50},
		{ServiceName: "other", OperationName: "GET /x", SpanCount: 5, ErrorCount: 5},
	}
	secs := IngressSections(ing, time.Hour, ops, nil, "web-dev", t0, t0.Add(time.Hour))
	if len(secs) != 2 || secs[0].Title.Params["span"] != 3600 {
		t.Fatalf("两节、状态分布带窗口：%+v", secs)
	}
	if r := secs[0].Rows; len(r) != 2 || r[0].Label.Params["code"] != "2xx" || *r[0].Value != 95 || r[1].Tone != model.ToneCrit || r[1].Unit != "percent" {
		t.Errorf("状态分布：%+v", r)
	}
	if it := secs[1].Items; len(it) != 2 || it[0].Text.Params["operation"] != "GET /a" || it[0].Text.Params["sharePct"] != 75.0 || it[0].Text.Params["errorPct"] != 6.0 {
		t.Errorf("出错的接口：%+v", it)
	}
	for _, it := range secs[1].Items {
		if _, has := it.Text.Params["count"]; has {
			t.Errorf("只给比例：%+v", it)
		}
	}
	quiet := IngressSections(nil, time.Hour, nil, errors.New("timeout"), "web-dev", t0, t0.Add(time.Hour))
	if quiet[0].Items[0].Text.Code != phrases.CodeEvidenceNoData || quiet[1].Items[0].Text.Code != phrases.CodeEvidenceQueryFailed {
		t.Errorf("没有数据 / 查询出错：%+v", quiet)
	}
	ok := &slo.IngressSLO{ServiceKey: ing.ServiceKey, TotalRequests: 200, StatusCodes: []slo.StatusCodeCount{{Code: "2xx", Count: 200}}}
	none := IngressSections(ok, time.Hour, []apm.OperationStats{{ServiceName: "web-dev", SpanCount: 3}}, nil, "web-dev", t0, t0.Add(time.Hour))
	if none[1].Items[0].Text.Code != phrases.CodeEvidenceNoErrors {
		t.Errorf("入口也没有 5xx：没有出错 %+v", none[1])
	}
}

// 入口这一层有 5xx、服务自己这一层没有出错的请求：写出这件事本身（入口返回了错误，服务没收到出错的请求），
// 不再只写「没有出错的请求」；两块的时间窗各自写明（状态分布是截至现在的 span，接口是故障链的时间轴）
func TestIngressSections_IngressErrorsNotInService(t *testing.T) {
	ing := &slo.IngressSLO{ServiceKey: "shop-web-80@kubernetes", TotalRequests: 30, StatusCodes: []slo.StatusCodeCount{{Code: "5xx", Count: 10}, {Code: "2xx", Count: 20}}}
	from, to := t0, t0.Add(40*time.Minute)
	secs := IngressSections(ing, 24*time.Hour, []apm.OperationStats{{ServiceName: "web-dev", OperationName: "GET /", SpanCount: 30}}, nil, "web-dev", from, to)
	if p := secs[1].Title.Params; p["fromAt"] != utc(from) || p["toAt"] != utc(to) {
		t.Errorf("接口那一节写明时间窗：%+v", secs[1].Title)
	}
	it := secs[1].Items
	if len(it) != 1 || it[0].Text.Code != phrases.CodeEvidenceIngressErrorsNotInService || it[0].Tone != model.ToneWarn {
		t.Fatalf("入口有 5xx、服务没有出错：%+v", it)
	}
	if p := it[0].Text.Params; p["errorPct"] != 33.3 || p["span"] != 86400 || p["fromAt"] != utc(from) || p["toAt"] != utc(to) {
		t.Errorf("两块各自的窗口与比例：%+v", p)
	}
}

// 运行时：各项这段时间的最高值（连接池各池相加）、回收停顿 P99；最近一次剖析按权限裁
func TestRuntimeSections(t *testing.T) {
	data := &apm.RuntimeData{Series: []apm.RuntimeSeries{
		{Metric: apm.RuntimeGoroutines, Points: []apm.RuntimeValue{{At: t0, Value: 40}, {At: t0.Add(time.Minute), Value: 300}}},
		{Metric: apm.RuntimePoolUsed, Pool: "a", Points: []apm.RuntimeValue{{At: t0, Value: 8}, {At: t0.Add(time.Minute), Value: 10}}},
		{Metric: apm.RuntimePoolUsed, Pool: "b", Points: []apm.RuntimeValue{{At: t0.Add(time.Minute), Value: 5}}},
		{Metric: apm.RuntimePoolMax, Pool: "a", Points: []apm.RuntimeValue{{At: t0, Value: 10}}},
		{Metric: apm.RuntimePoolMax, Pool: "b", Points: []apm.RuntimeValue{{At: t0, Value: 5}}},
		{Metric: apm.RuntimePoolPending, Pool: "a", Points: []apm.RuntimeValue{{At: t0.Add(time.Minute), Value: 7}}},
	}, Quantiles: []apm.RuntimeQuantile{{Metric: apm.RuntimeGCPause, P99: 35}}}
	sec := RuntimeSection(data, nil)
	if !eq(secCodes(sec), phrases.CodeKVGoroutines, phrases.CodeKVPoolUsed, phrases.CodeKVPoolMax, phrases.CodeKVPoolPending, phrases.CodeKVGCPauseP99) {
		t.Fatalf("有哪项给哪项：%v", secCodes(sec))
	}
	if *sec.Rows[0].Value != 300 || *sec.Rows[1].Value != 15 || *sec.Rows[2].Value != 15 || sec.Rows[1].Tone != model.ToneCrit || sec.Rows[3].Tone != model.ToneWarn || sec.Rows[4].Unit != "ms" {
		t.Errorf("最高值与色调：%+v", sec.Rows)
	}
	if s := RuntimeSection(nil, errors.New("x")); s.Items[0].Text.Code != phrases.CodeEvidenceQueryFailed {
		t.Errorf("查询出错：%+v", s)
	}

	p := &model.ProfileSummary{Kind: "goroutine", CapturedAt: "2026-11-30T05:04:00Z", Note: &model.ProfileNote{Code: model.ProfileNoteBlockedOnDB, Params: map[string]any{"count": 30, "pct": 80}}}
	if s := ProfileSection(p, nil, false); !s.Locked || s.Permission != model.EvidencePermProfiles || len(s.Items) != 0 {
		t.Errorf("没有 profiles.read 时锁住、不带内容：%+v", s)
	}
	s := ProfileSection(p, nil, true)
	if s.Locked || s.Items[0].Text.Code != phrases.CodeEvidenceProfile || s.Items[0].Text.Params["profileKind"] != "goroutine" || s.Items[0].Sub == nil || s.Items[0].Sub.Code != model.ProfileNoteBlockedOnDB {
		t.Errorf("最近一次剖析：%+v", s)
	}
	if s := ProfileSection(nil, nil, true); s.Items[0].Text.Code != phrases.CodeEvidenceProfileNone {
		t.Errorf("没抓过：%+v", s)
	}
}

// 依赖：数据库按语句、服务按接口，取 P99 最慢的；同一时刻的日志按权限裁
func TestDependencySections(t *testing.T) {
	db := laneOf("dependency", "", "mysql:shop", model.ChainRoleContext)
	db.Entity.Kind = "database"
	stats := []apm.DBOperationStats{
		{DBSystem: "mysql", DBName: "shop", Operation: "SELECT", Table: "orders", P99Ms: 900, ErrorRate: 0.02},
		{DBSystem: "mysql", DBName: "shop", Operation: "UPDATE", Table: "stock", P99Ms: 1500},
		{DBSystem: "redis", DBName: "", Operation: "GET", P99Ms: 5000},
	}
	sec, ok := SlowCallsSection(db, stats, nil, nil, "", apm.ServiceScope{})
	if !ok || len(sec.Items) != 2 || sec.Items[0].Text.Params["table"] != "stock" || sec.Items[1].Text.Params["errorPct"] != 2.0 || sec.Items[1].Tone != model.ToneWarn {
		t.Errorf("数据库按语句：%+v", sec.Items)
	}
	svc := laneOf("dependency", "shop", "inventory", model.ChainRoleContext)
	svc.Entity.Kind = "service"
	ops := []apm.OperationStats{{ServiceName: "inventory-dev", OperationName: "GET /stock", P99Ms: 800, SuccessRate: 1}, {ServiceName: "x", OperationName: "y", P99Ms: 9000}}
	sec, ok = SlowCallsSection(svc, nil, ops, nil, "inventory-dev", apm.ServiceScope{Namespace: "shop"})
	if !ok || len(sec.Items) != 1 || sec.Items[0].Text.Code != phrases.CodeEvidenceOpCall || sec.Items[0].Text.Params["errorPct"] != 0.0 {
		t.Errorf("服务按接口（按链路名）：%+v", sec.Items)
	}
	// 别的命名空间里同名服务的接口不混进来（新版 Agent 的行带命名空间）
	scoped := []apm.OperationStats{
		{ServiceName: "inventory-dev", Namespace: "shop", OperationName: "GET /stock", P99Ms: 800, SuccessRate: 1},
		{ServiceName: "inventory-dev", Namespace: "shop-b", OperationName: "GET /other", P99Ms: 9000, SuccessRate: 1},
	}
	if sec, _ = SlowCallsSection(svc, nil, scoped, nil, "inventory-dev", apm.ServiceScope{Namespace: "shop"}); len(sec.Items) != 1 || sec.Items[0].Text.Params["operation"] != "GET /stock" {
		t.Errorf("只取这一环命名空间里的：%+v", sec.Items)
	}
	// 范围带环境时只取这个环境的（两个环境里同名的服务各算各的）
	dev := "dev"
	envScoped := []apm.OperationStats{
		{ServiceName: "inventory-dev", Namespace: "shop", Environment: "dev", OperationName: "GET /stock", P99Ms: 800, SuccessRate: 1},
		{ServiceName: "inventory-dev", Namespace: "shop", Environment: "prod", OperationName: "GET /other", P99Ms: 9000, SuccessRate: 1},
	}
	if sec, _ = SlowCallsSection(svc, nil, envScoped, nil, "inventory-dev", apm.ServiceScope{Namespace: "shop", Env: &dev}); len(sec.Items) != 1 || sec.Items[0].Text.Params["operation"] != "GET /stock" {
		t.Errorf("只取这个环境的：%+v", sec.Items)
	}
	ext := laneOf("dependency", "", "api.stripe.com", model.ChainRoleContext)
	if _, ok := SlowCallsSection(ext, nil, nil, nil, "", apm.ServiceScope{}); ok {
		t.Errorf("外部下游没有语句统计，不给这一节")
	}

	logs := []logmodel.Entry{{Timestamp: t0, Severity: "ERROR", Body: "dial tcp: i/o timeout"}, {Timestamp: t0, Severity: "INFO", Body: "ok"}}
	if s := LogsSection(logs, nil, false); !s.Locked || s.Permission != model.EvidencePermLogs || len(s.Items) != 0 {
		t.Errorf("没有 logs.read 时锁住：%+v", s)
	}
	s := LogsSection(logs, nil, true)
	if len(s.Items) != 2 || s.Items[0].Text.Params["body"] != "dial tcp: i/o timeout" || s.Items[0].Tone != model.ToneCrit || s.Items[0].Sub.Params["level"] != "ERROR" {
		t.Errorf("日志：%+v", s.Items)
	}
}

// 日志的配色与 Agent 的错误计数、筛选同一张级别类别表（model_v3/log）：错误类的每个级别都标红、警告类的都标黄，大小写不论
func TestLogsSection_ToneFollowsLevelClasses(t *testing.T) {
	for level, want := range map[string]model.Tone{logmodel.LevelError: model.ToneCrit, logmodel.LevelWarn: model.ToneWarn, logmodel.LevelInfo: model.ToneOK} {
		for _, sev := range logmodel.SeveritiesOf(level) {
			for _, written := range []string{sev, strings.ToLower(sev)} {
				s := LogsSection([]logmodel.Entry{{Severity: written, Body: "x"}}, nil, true)
				if len(s.Items) != 1 || s.Items[0].Tone != want {
					t.Errorf("%s：%+v，应为 %v", written, s.Items, want)
				}
			}
		}
	}
	if s := LogsSection([]logmodel.Entry{{Severity: "DEBUG", Body: "x"}}, nil, true); s.Items[0].Tone != model.ToneOK {
		t.Errorf("其余级别不标色：%+v", s.Items)
	}
}

// Pod：被终止时的值（最后一次被终止那一格）、实际用量与估算需要；没有建议时说明
func TestPodMemorySection(t *testing.T) {
	l := laneOf("pod", "shop", "web-1", model.ChainRoleRoot)
	l.Marks = []model.ChainMark{{Index: 1, Kind: "oom_killed", Count: 2}, {Index: 2, Kind: "backoff", Count: 1}}
	times := []string{"2026-11-30T05:00:00Z", "2026-11-30T05:01:00Z", "2026-11-30T05:02:00Z"}
	view := &model.PodSeriesView{Points: []model.PodSeriesPoint{{At: times[0], Value: 4e8, Max: 4e8}, {At: times[1], Value: 5.3e8, Max: 5.3e8}}}
	mem := 6e8
	item := &model.RightsizingItem{Containers: []model.RightsizingContainer{{Name: "app", Memory: model.ResourceUse{P95: &mem, Max: &mem}}},
		Suggestion: &model.RightsizingSuggestion{Container: "app", Resource: "memory", To: 1 << 30}}
	sec := PodMemorySection(l, times, view, nil, item, nil)
	if !eq(secCodes(sec), phrases.CodeEvidenceMemoryAtKill, phrases.CodeEvidenceMemoryUsage, phrases.CodeEvidenceMemorySuggest) || sec.Items[0].Text.Params["atKillBytes"] != 5.3e8 {
		t.Errorf("被终止时、用量、建议：%+v", sec.Items)
	}
	none := PodMemorySection(l, times, nil, nil, nil, nil)
	if !eq(secCodes(none), phrases.CodeEvidenceMemoryNoSeries, phrases.CodeEvidenceMemoryNoEstimate) {
		t.Errorf("没有曲线、没有建议：%v", secCodes(none))
	}
}

// 节点：这个节点要注意的硬件项；都正常时说全部通过；没有它的读数时说没有数据
func TestHardwareSection(t *testing.T) {
	h := &model.HardwareHealthResponse{Rows: []model.HardwareRow{{NodeName: "n1"}, {NodeName: "n2"}},
		Issues: []model.HardwareIssue{{NodeName: "n1", Part: model.HardwarePartCPUTemp, Status: model.HardwareCrit}, {NodeName: "n2", Part: model.HardwarePartFan, Status: model.HardwareWarn}}}
	if s := HardwareSection("n1", h, nil); len(s.Items) != 1 || s.Items[0].Text.Code != phrases.CodeNodeHardware || s.Items[0].Text.Params["part"] != model.HardwarePartCPUTemp || s.Items[0].Tone != model.ToneCrit {
		t.Errorf("n1：%+v", s.Items)
	}
	h.Rows = append(h.Rows, model.HardwareRow{NodeName: "n3"})
	if s := HardwareSection("n3", h, nil); s.Items[0].Text.Code != phrases.CodeNodeHardwareOK {
		t.Errorf("n3 全部通过：%+v", s.Items)
	}
	if s := HardwareSection("n9", h, nil); s.Items[0].Text.Code != phrases.CodeEvidenceNoData {
		t.Errorf("没有读数：%+v", s.Items)
	}
	if s := HardwareSection("n1", nil, errors.New("x")); s.Items[0].Text.Code != phrases.CodeEvidenceQueryFailed {
		t.Errorf("查询出错：%+v", s.Items)
	}
}
