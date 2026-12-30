package collectorconfig

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func appParams() AgentParams {
	p := agentParams()
	p.Apps = AppParams{GRPC: "192.0.2.10:19317", HTTP: "192.0.2.10:19318"}
	return p
}

// 收应用的：别的一样不动，多出来的是这些
func TestRender_AgentTakesApps(t *testing.T) {
	without, with := agentParams().layout(), appParams().layout()
	want := map[string]any{
		"receivers.pod_intake":           podIntake{GRPC: "192.0.2.10:19317", HTTP: "192.0.2.10:19318", Limit: "intake_limit"},
		"extensions.intake_limit":        intakeLimit{MaxRequests: 4, MiBPerPlace: 5, RefuseAboveMiB: 80},
		"processors.memory_limiter/apps": memoryLimiter{CheckInterval: "100ms", LimitMiB: 100, SpikeLimitMiB: 20},
		"exporters.otlp_http/apps": otlpHTTPExporter{Endpoint: "http://station.example.com:4318", Timeout: "10s", Retry: retryForever(),
			Queue: sendingQueue{Sizer: "bytes", Size: 24 << 20, Consumers: 4}},
	}
	for _, section := range []struct {
		name         string
		with, before components
	}{{"receivers", with.Receivers, without.Receivers}, {"processors", with.Processors, without.Processors}, {"exporters", with.Exporters, without.Exporters}, {"extensions", with.Extensions, without.Extensions}} {
		for id, got := range section.with {
			if old, ok := section.before[id]; ok {
				if !reflect.DeepEqual(got, old) {
					t.Errorf("%s.%s 变了：%+v，原来 %+v", section.name, id, got, old)
				}
				continue
			}
			key := section.name + "." + id
			if !reflect.DeepEqual(got, want[key]) {
				t.Errorf("%s = %+v，要 %+v", key, got, want[key])
			}
			delete(want, key)
		}
	}
	if len(want) > 0 {
		t.Errorf("少了 %v", slices.Collect(maps.Keys(want)))
	}
	// 三种信号各一条，中间没有攒批的一步：它先回「收下了」，后面排不进去就丢了
	for _, signal := range []string{"traces", "metrics", "logs"} {
		if got := with.Service.Pipelines[signal+"/apps"]; !reflect.DeepEqual(got, pipeline{Receivers: []string{"pod_intake"}, Processors: []string{"memory_limiter/apps"}, Exporters: []string{"otlp_http/apps"}}) {
			t.Errorf("%s：%+v", signal, got)
		}
		delete(with.Service.Pipelines, signal+"/apps")
	}
	if !reflect.DeepEqual(with.Service.Pipelines, without.Service.Pipelines) || !slices.Contains(with.Service.Extensions, "intake_limit") {
		t.Errorf("管道 %+v，扩展 %v", with.Service.Pipelines, with.Service.Extensions)
	}
}

// 几样都做时，内存用上去先停应用的，再停日志，读机器的最后；只做一样的用满
func TestAgentMemory_AppsGiveWayFirst(t *testing.T) {
	refusesFrom := func(m MemoryParams) int { return m.LimitMiB - m.SpikeLimitMiB }
	all := appParams()
	all.Logs = LogParams{Namespaces: []string{"shop"}, PositionDir: "/var/lib/agent"}
	m := all.memory()
	if apps, logs, node := refusesFrom(m.apps), refusesFrom(m.logs), refusesFrom(m.node); !(apps < logs && logs < node) || m.node != all.Memory {
		t.Errorf("应用 %d、日志 %d、机器 %d", apps, logs, node)
	}
	withoutLogs := appParams()
	if m := withoutLogs.memory(); !(refusesFrom(m.apps) < refusesFrom(m.node)) {
		t.Errorf("不收日志时：%+v", m)
	}
	onlyApps := appParams()
	onlyApps.NodeExporter = NodeExporterParams{}
	if m := onlyApps.memory(); m.apps != onlyApps.Memory {
		t.Errorf("只收应用的：%+v", m)
	}
	if _, err := Render(onlyApps); err != nil {
		t.Errorf("只收应用的也算有事做：%v", err)
	}
}

func TestAppParams_Validate(t *testing.T) {
	for name, c := range map[string]struct {
		apps AppParams
		want string
	}{
		"只给了一个": {AppParams{GRPC: "192.0.2.10:19317"}, "HTTP 的地址"},
		"没有主机":  {AppParams{GRPC: ":19317", HTTP: "192.0.2.10:19318"}, "gRPC 的地址"},
		"两个一样":  {AppParams{GRPC: "192.0.2.10:19317", HTTP: "192.0.2.10:19317"}, "不能一样"},
	} {
		p := appParams()
		p.Apps = c.apps
		if _, err := Render(p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s：%v", name, err)
		}
	}
}
