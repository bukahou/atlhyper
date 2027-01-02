package alert

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// whatSamples 「出了什么事」的共用样例：通知写的句子与页面拿到的那几样，页面的测试拿同一份核对两边的字对得上
const whatSamples = "../../../atlhyper_web/src/lib/incident/testdata/what-happened.json"

var updateWhatSamples = flag.Bool("update-what-samples", false, "重写页面核对用的「出了什么事」样例")

type whatSample struct {
	Name string              `json:"name"`
	What *aiops.IncidentWhat `json:"what"`
	// Notice 通知里的那一句，按语言
	Notice map[wording.Language]string `json:"notice"`
}

func f64(v float64) *float64 { return &v }

func ptr[T any](v T) *T { return &v }

func whatCases() map[string]aiops.Happened {
	at := time.Date(2026, 1, 8, 4, 40, 0, 0, time.UTC)
	problem := func(p aiops.IncidentProblem) aiops.Happened { return aiops.Happened{At: at, Problem: &p} }
	serving := func(h aiops.Happened, desired, available int) aiops.Happened {
		h.Serving = &aiops.WorkloadReplicas{Desired: desired, Available: available}
		return h
	}
	level := func(signal string, unit aiops.UsualUnit, now float64, usual *float64) aiops.Happened {
		return problem(aiops.IncidentProblem{Signal: signal, Level: &aiops.SignalLevel{Unit: unit, Now: now, Usual: usual}})
	}
	worse := func(signal string, u aiops.WorseThanUsual) aiops.Happened {
		u.Since, u.Days = at.Add(-25*time.Minute), 7
		return problem(aiops.IncidentProblem{Signal: signal, Usual: &u})
	}
	return map[string]aiops.Happened{
		"01 failing": level(aiops.SignalAPMErrors, aiops.UsualPercent, 40, f64(0.12)),
		"02 failing, usual unknown, some replicas down": serving(level(aiops.SignalAPMErrors, aiops.UsualPercent, 22.4, nil), 3, 2),
		"03 failing for a while, one endpoint": worse(aiops.SignalAPMErrors, aiops.WorseThanUsual{Unit: aiops.UsualPercent, Now: f64(12), SameTime: f64(0.3), Earlier: f64(0.2),
			Operation: &aiops.WorseOperation{Name: "POST /orders", SharePercent: 30, Now: 40, Usual: f64(0.2)}}),
		"04 slow": worse(aiops.SignalAPMLatency, aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: f64(1172), SameTime: f64(44), Earlier: f64(41),
			Operation: &aiops.WorseOperation{Name: "GET /cart", SharePercent: 6, Now: 1890, Usual: f64(210)}}),
		"05 slow, endpoint not seen before": worse(aiops.SignalAPMLatency, aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: f64(480), SameTime: f64(230),
			Operation: &aiops.WorseOperation{Name: "GET /export", SharePercent: 12, Now: 2400}}),
		"06 slow, P99":        level(aiops.SignalAPMLatency, aiops.UsualP99Ms, 2050, f64(310)),
		"07 slow, average":    level(aiops.SignalAPMLatency, aiops.UsualAverageMs, 640, f64(90)),
		"08 no requests":      worse(aiops.SignalRequestDrop, aiops.WorseThanUsual{Unit: aiops.UsualPerMinute, Now: f64(0), SameTime: f64(120)}),
		"09 few requests":     worse(aiops.SignalRequestDrop, aiops.WorseThanUsual{Unit: aiops.UsualPerMinute, Now: f64(3), SameTime: f64(120), Earlier: f64(140)}),
		"10 requests off":     level(aiops.SignalRequestVolume, aiops.UsualPerSecond, 0.2, f64(3.1)),
		"11 error logs":       problem(aiops.IncidentProblem{Signal: aiops.SignalLogErrors, Level: &aiops.SignalLevel{Unit: aiops.UsualPer5Min, Now: 1200, Usual: f64(90)}, LogServices: []string{"checkout", "cart"}}),
		"12 accepted usual":   worse(aiops.SignalAPMLatency, aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: f64(900), SameTime: f64(200), Accepted: f64(410)}),
		"13 container":        serving(problem(aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "CrashLoopBackOff"}), 2, 0),
		"14 not ready":        serving(problem(aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "NotReady"}), 1, 0),
		"15 restarted":        serving(problem(aiops.IncidentProblem{Signal: aiops.SignalRestarts}), 2, 2),
		"16 event":            serving(problem(aiops.IncidentProblem{Signal: aiops.SignalK8sEvent, Reason: "FailedScheduling"}), 3, 1),
		"17 node":             problem(aiops.IncidentProblem{Signal: aiops.SignalNodeDown, Reason: "not_ready"}),
		"18 replicas":         serving(problem(aiops.IncidentProblem{Signal: aiops.SignalWorkloadUnavailable, Reason: "50"}), 4, 2),
		"19 no pods":          problem(aiops.IncidentProblem{Signal: aiops.SignalWorkloadUnavailable, NoPods: &aiops.NoPods{Desired: 2, Since: at}}),
		"20 memory killed":    {At: at, Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: aiops.ReasonOOMKilled}, MemoryKill: &aiops.MemoryKill{Container: "checkout", Limit: "512Mi", At: at, Restarts: 3, Back: true}},
		"21 unreachable":      {At: at, Detector: &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "shop.example.com", Value: 3}, Behind: &aiops.EntryBehind{Subject: "shop/deployment/web", Desired: 2}},
		"27 cert expired":     {At: at, Detector: &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "shop.example.com", Value: 3, Reason: "cert_expired"}},
		"22 certificate":      {At: at, Detector: &aiops.DetectorTrigger{Key: ProbeCheckCertExpiring, Target: "shop.example.com", Value: 6}},
		"23 condition":        {At: at, Condition: &aiops.ConditionTrigger{Name: "checkout P99", Metric: "service.p99_ms", Op: aiops.ConditionOpAbove, Threshold: 800, Value: 1240, Unit: "ms"}},
		"24 no own signal":    {At: at, Problem: nil, Serving: nil, Condition: nil, MemoryKill: &aiops.MemoryKill{}},
		"25 rollout":          problem(aiops.IncidentProblem{Signal: aiops.SignalRolloutStuck, Rollout: &aiops.StuckRollout{Since: at.Add(-20 * time.Minute), Reason: aiops.RolloutImagePull, Container: "checkout", OldServing: true, Available: 3, Desired: 3}}),
		"28 new version down": {At: at, Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "CrashLoopBackOff"}, Serving: &aiops.WorkloadReplicas{Desired: 3, Available: 3, Updated: 1, NewVersionDown: true}},
		"29 one slow endpoint": worse(aiops.SignalAPMLatency, aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: f64(3600), SameTime: f64(1700), Earlier: f64(1640), OnlyOperation: true,
			Operation: &aiops.WorseOperation{Name: "POST /login", SharePercent: 4.2, Now: 3600, Usual: f64(1700)}}),
		"30 one slow endpoint, tiny share": worse(aiops.SignalAPMLatency, aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: f64(820), SameTime: f64(390), OnlyOperation: true,
			Operation: &aiops.WorseOperation{Name: "GET /export", SharePercent: 0.34, Now: 820, Usual: f64(390)}}),
		"31 machine silent": {At: at, Detector: &aiops.DetectorTrigger{Key: aiops.DetectorMachineSilent, Target: "backup-01", Value: 1,
			Silent: &aiops.SilentMachines{Names: []string{"backup-01"}, Count: 1, Since: at.Add(-5 * time.Minute), LastSeenAt: at.Add(-5 * time.Minute), DiskPct: f64(72.4)}}},
		"32 some machines silent": {At: at, Detector: &aiops.DetectorTrigger{Key: aiops.DetectorMachineSilent, Target: "backup-01", Value: 5,
			Silent: &aiops.SilentMachines{Names: []string{"backup-01", "edge-02", "report-vm"}, Count: 5, Since: at.Add(-7 * time.Minute)}}},
		"33 all machines silent": {At: at, Detector: &aiops.DetectorTrigger{Key: aiops.DetectorMachineSilent, Target: "backup-01", Value: 3,
			Silent: &aiops.SilentMachines{Names: []string{"backup-01", "edge-02", "report-vm"}, Count: 3, All: true, Since: at.Add(-7 * time.Minute)}}},
		"34 script failed": {At: at, Detector: &aiops.DetectorTrigger{Key: aiops.DetectorScriptFailed, Target: "report-vm/nightly-report", Value: 1,
			Script: &aiops.ScriptTrouble{Machine: "report-vm", Script: "nightly-report", Since: at.Add(-3 * time.Minute), LastAt: at.Add(-3 * time.Minute), ExitCode: ptr(1), Seconds: ptr[int64](4), UsualSeconds: ptr[int64](360), Failures: 1, Runs: 30}}},
		"35 script of a timer failed": {At: at, Detector: &aiops.DetectorTrigger{Key: aiops.DetectorScriptFailed, Target: "report-vm/tidy.timer", Value: 4,
			Script: &aiops.ScriptTrouble{Machine: "report-vm", Script: "tidy.timer", Since: at.Add(-50 * time.Hour), LastAt: at.Add(-2 * time.Hour), Failures: 4, Runs: 9}}},
		"36 script late": {At: at, Detector: &aiops.DetectorTrigger{Key: aiops.DetectorScriptLate, Target: "report-vm/sync-orders@app", Value: 1,
			Script: &aiops.ScriptTrouble{Machine: "report-vm", Script: "sync-orders@app", Since: at.Add(-100 * time.Minute), LastAt: at.Add(-160 * time.Minute), EverySeconds: 3600}}},
		"37 container stopped": {At: at, Detector: &aiops.DetectorTrigger{Key: aiops.DetectorContainerStopped, Target: "shop-docker/shop-worker", Value: 1,
			Container: &aiops.ContainerTrouble{Machine: "shop-docker", Container: "shop-worker", Image: "shop/worker:2.4.1", Since: at.Add(-11 * time.Minute), RanFor: 9 * 86400}}},
		"38 disk filling": {At: at, Detector: &aiops.DetectorTrigger{Key: aiops.DetectorDiskFilling, Target: "node-1/data", Value: 84,
			Disk: &aiops.DiskTrouble{Host: "node-1", Mount: "/data", Role: "data", TotalBytes: 2000 << 30, LeftBytes: 310 << 30, LeftPct: 15.5, Days: f64(12.4)}}},
		"39 system disk of a machine": {At: at, Detector: &aiops.DetectorTrigger{Key: aiops.DetectorDiskFilling, Target: "backup-01/", Value: 93,
			Disk: &aiops.DiskTrouble{Host: "backup-01", Outside: true, Mount: "/", Role: "system", TotalBytes: 100 << 30, LeftBytes: 7 << 30, LeftPct: 7}}},
		"40 redis almost full, two more things": {At: at, Detector: middlewareTrigger("redis/shop/cache",
			aiops.MiddlewareFact{Code: "memory_full", Tone: "crit", Pod: "cache-0", Instances: 2, Value: f64(1.94 * (1 << 30)), Limit: f64(2 << 30), Pct: f64(97.04)},
			aiops.MiddlewareFact{Code: "connections_rejected", Tone: "warn", Pod: "cache-0", Instances: 1, Value: f64(12)},
			aiops.MiddlewareFact{Code: "lagging", Tone: "warn", Pod: "cache-1", Instances: 1, Value: f64(80 << 20), Seconds: ptr[int64](3)}, aiops.MiddlewareFact{Code: "evicting", Tone: "warn"})},
		"41 tidb store down":        {At: at, Detector: middlewareTrigger("tidb/shop/orders", aiops.MiddlewareFact{Code: "stores_down", Tone: "crit", Value: f64(1)}, aiops.MiddlewareFact{Code: "replicas_missing", Tone: "warn", Value: f64(120)})},
		"42 replica has gone quiet": {At: at, Detector: middlewareTrigger("redis/shop/cache", aiops.MiddlewareFact{Code: "lagging", Tone: "warn", Pod: "cache-1", Instances: 1, Value: f64(1 << 20), Seconds: ptr[int64](45)})},
		"43 account stopped, a replica behind": {At: at, Detector: middlewareTrigger("postgresql/shop/orders", aiops.MiddlewareFact{Code: "account_stopped", Tone: "warn", Pod: "orders-1", Instances: 1},
			aiops.MiddlewareFact{Code: "behind", Tone: "warn", Pod: "orders-2", Instances: 1, Seconds: ptr[int64](320)})},
		"44 disk growing bad sectors, raid short of a disk": {At: at, Detector: hardwareTrigger("node-1", false,
			aiops.HardwareFact{Part: "disk", Name: "sda", Model: "EXAMPLE HDD 8TB", Code: "sectors_growing", Tone: "crit", Value: f64(12), From: f64(3)},
			aiops.HardwareFact{Part: "array", Name: "md0", Code: "array_missing", Tone: "crit", Value: f64(1), From: f64(4)},
			aiops.HardwareFact{Part: "disk", Name: "nvme0n1", Model: "EXAMPLE NVME", Code: "wear_high", Tone: "warn", Value: f64(92.4)}, aiops.HardwareFact{Part: "memory", Code: "memory_corrected", Tone: "warn", Value: f64(14)})},
		"45 disk says it is failing": {At: at, Detector: hardwareTrigger("backup-01", true, aiops.HardwareFact{Part: "disk", Name: "sdb", Model: "EXAMPLE HDD 4TB", Code: "failing", Tone: "crit"})},
		"46 disk wearing out":        {At: at, Detector: hardwareTrigger("node-1", false, aiops.HardwareFact{Part: "disk", Name: "sda", Model: "EXAMPLE SSD", Code: "wearing_out", Tone: "warn", Value: f64(74.6)})},
		"47 memory":                  {At: at, Detector: hardwareTrigger("node-1", false, aiops.HardwareFact{Part: "memory", Code: "memory_uncorrected", Tone: "crit", Value: f64(2)})},
		"48 zfs pool":                {At: at, Detector: hardwareTrigger("nas-1", true, aiops.HardwareFact{Part: "pool", Name: "tank", Code: "pool_degraded", Tone: "crit"})},
		"49 warning logs":            problem(aiops.IncidentProblem{Signal: aiops.SignalLogWarnings}),
		"26 other signal":            problem(aiops.IncidentProblem{Signal: aiops.SignalClusterDNS, Reason: aiops.PlatformDNSAll}),
	}
}

func hardwareTrigger(host string, outside bool, facts ...aiops.HardwareFact) *aiops.DetectorTrigger {
	return &aiops.DetectorTrigger{Key: aiops.DetectorHardwareFailing, Target: host, Value: len(facts), Hardware: &aiops.HardwareTrouble{Host: host, Outside: outside, Findings: facts}}
}

func middlewareTrigger(id string, facts ...aiops.MiddlewareFact) *aiops.DetectorTrigger {
	m := aiops.NewMiddlewareTrouble(id)
	m.Findings = facts
	return &aiops.DetectorTrigger{Key: aiops.DetectorMiddlewareTrouble, Target: id, Value: len(facts), Middleware: m}
}

func buildWhatSamples(t *testing.T) []byte {
	t.Helper()
	var samples []whatSample
	for name, h := range whatCases() {
		facts := SummaryFacts{Code: SummaryEscalated, At: h.At, Problem: h.Problem, MemoryKill: h.MemoryKill, Condition: h.Condition, Detector: h.Detector, Serving: h.Serving, Behind: h.Behind}
		s := whatSample{Name: name, What: aiops.WhatOf(&h), Notice: map[wording.Language]string{}}
		for _, lang := range []wording.Language{wording.Chinese, wording.Japanese, wording.English} {
			s.Notice[lang] = facts.now(wording.Of(lang))
		}
		samples = append(samples, s)
	}
	sortSamples(samples)
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(samples); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// 通知的字或页面拿到的那几样改了，样例要跟着重写（go test ./atlhyper_master/notify/alert -run TestWhatHappened -update-what-samples），页面的测试据此核对它那一边的字
func TestWhatHappened_SamplesForThePage(t *testing.T) {
	built := buildWhatSamples(t)
	if *updateWhatSamples {
		if err := os.WriteFile(whatSamples, built, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	kept, err := os.ReadFile(whatSamples)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(kept, built) {
		t.Fatal("页面核对用的样例与现在的通知对不上：加 -update-what-samples 重写，再跑页面的测试")
	}
}

func sortSamples(samples []whatSample) {
	slices.SortFunc(samples, func(a, b whatSample) int { return strings.Compare(a.Name, b.Name) })
}
