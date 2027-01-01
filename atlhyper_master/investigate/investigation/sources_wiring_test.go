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
	store, podSeries, nodeHistory := &struct{ datahub.Store }{}, &struct{ objectstate.PodSeriesReader }{}, &struct{ objectstate.AgentQuerySource }{}
	events := &struct{ casefile.EventHistoryReader }{}
	e := NewEnricher(casefile.Sources{
		IncidentRepo: repo, ReportRepo: reports, Store: store, PodSeries: podSeries, NodeHistory: nodeHistory, Events: events,
		TestTools:     testtools.List{Namespaces: []string{"load-test"}},
		AnalysisLevel: 2, AnalysisAllow: func(p string) bool { return p == "logs.read" },
	}, nil)
	src := &e.sources
	if src.IncidentRepo != repo || src.ReportRepo != reports || src.Store != store || src.PodSeries != podSeries || src.NodeHistory != nodeHistory || src.Events != events ||
		!src.TestTools.HasNamespace("load-test") || src.AnalysisLevel != 2 || !src.AnalysisAllow("logs.read") || src.AnalysisAllow("other") {
		t.Fatal("造的时候给的没进 sources")
	}
	plans, targets := &struct{ casefile.PlanLister }{}, &struct {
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
		{"SetCodeLocations", func() { e.SetCodeLocations(nil, nil, nil) }, func() any { return src.Code != nil }, func() any { return true }},
	} {
		c.set()
		if got := c.got(); got != c.want() {
			t.Errorf("%s 填的不是写材料那边读的那一份：%v", c.name, got)
		}
	}
}
