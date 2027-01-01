package investigation

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/objectstate"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/testtools"
)

// 装配时各个 Set* 填的就是 Enricher 持有的那一份：启动之后才填的，写材料那边也看得到
func TestSetters_FillTheSharedSources(t *testing.T) {
	repo, reports := &struct {
		database.AIOpsIncidentRepository
	}{}, &struct{ database.AIReportRepository }{}
	e := NewEnricher(repo, reports, nil)
	src := &e.sources
	if src.IncidentRepo != repo || src.ReportRepo != reports {
		t.Fatal("NewEnricher 收的两个库没进 sources")
	}
	store, podSeries, nodeHistory := &struct{ datahub.Store }{}, &struct{ objectstate.PodSeriesReader }{}, &struct{ objectstate.AgentQuerySource }{}
	events, plans, targets := &struct{ casefile.EventHistoryReader }{}, &struct{ casefile.PlanLister }{}, &struct {
		casefile.ConditionTargetDescriber
	}{}
	probes, entries, platform := &struct{ casefile.ProbeTargetReader }{}, &struct{ entrypath.IncidentPaths }{}, &struct{ casefile.PlatformHealthReader }{}
	writing, links, details, tools := &struct{ casefile.WritingLanguageSource }{}, &struct{ casefile.LinkReader }{}, &struct{ casefile.IncidentDetailReader }{}, &struct{ casefile.ToolInvoker }{}
	tokyo := time.FixedZone("JST", 9*3600)
	for _, c := range []struct {
		name      string
		set       func()
		got, want func() any
	}{
		{"SetStore", func() { e.SetStore(store) }, func() any { return src.Store }, func() any { return store }},
		{"SetPodMetrics", func() { e.SetPodMetrics(podSeries) }, func() any { return src.PodSeries }, func() any { return podSeries }},
		{"SetNodeHistory", func() { e.SetNodeHistory(nodeHistory) }, func() any { return src.NodeHistory }, func() any { return nodeHistory }},
		{"SetEventSource", func() { e.SetEventSource(events) }, func() any { return src.Events }, func() any { return events }},
		{"SetPlanSource", func() { e.SetPlanSource(plans) }, func() any { return src.PlanSource }, func() any { return plans }},
		{"SetConditionTargets", func() { e.SetConditionTargets(targets) }, func() any { return src.Targets }, func() any { return targets }},
		{"SetProbeTargets", func() { e.SetProbeTargets(probes) }, func() any { return src.ProbeTargets }, func() any { return probes }},
		{"SetEntryPaths", func() { e.SetEntryPaths(entries) }, func() any { return src.EntryPaths }, func() any { return entries }},
		{"SetPlatformHealth", func() { e.SetPlatformHealth(platform) }, func() any { return src.Platform }, func() any { return platform }},
		{"SetWritingLanguage", func() { e.SetWritingLanguage(writing) }, func() any { return src.Writing }, func() any { return writing }},
		{"SetLinks", func() { e.SetLinks(links) }, func() any { return src.Links }, func() any { return links }},
		{"SetIncidentDetails", func() { e.SetIncidentDetails(details) }, func() any { return src.Details }, func() any { return details }},
		{"SetTools", func() { e.SetTools(tools) }, func() any { return src.Tools }, func() any { return tools }},
		{"SetTimeZone", func() { e.SetTimeZone(tokyo) }, func() any { return src.Location }, func() any { return tokyo }},
		{"SetTestTools", func() { e.SetTestTools(testtools.List{Namespaces: []string{"load-test"}}) },
			func() any { return src.TestTools.HasNamespace("load-test") }, func() any { return true }},
		{"SetCodeLocations", func() { e.SetCodeLocations(nil, nil, nil) }, func() any { return src.Code != nil }, func() any { return true }},
		{"SetAnalysisToolPolicy（哪一级）", func() { e.SetAnalysisToolPolicy(2, func(p string) bool { return p == "logs.read" }) },
			func() any { return src.AnalysisLevel }, func() any { return 2 }},
		{"SetAnalysisToolPolicy（权限）", func() {}, func() any { return src.AnalysisAllow("logs.read") && !src.AnalysisAllow("other") }, func() any { return true }},
	} {
		c.set()
		if got := c.got(); got != c.want() {
			t.Errorf("%s 填的不是写材料那边读的那一份：%v", c.name, got)
		}
	}
}
