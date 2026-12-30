package machines

import (
	"slices"
	"strings"
	"testing"
)

// 收应用的那一份：口只开在本机，有 Docker 的另开在它的网桥上；三种各排各的队，送到应用的那几个路径，⛔ 不与机器自己的混
func TestCollectorConfig_Apps(t *testing.T) {
	endpoints := func(c collectorSettings) (out []string) {
		for name, r := range c.Receivers {
			for protocol, p := range r["protocols"].(map[string]any) {
				out = append(out, name+" "+protocol+" "+p.(map[string]any)["endpoint"].(string))
			}
		}
		slices.Sort(out)
		return out
	}
	for bridge, want := range map[bool][]string{
		false: {"otlp/machine grpc 127.0.0.1:${env:APPS_GRPC_PORT}", "otlp/machine http 127.0.0.1:${env:APPS_HTTP_PORT}"},
		true: {"otlp/containers grpc ${env:APPS_DOCKER}:${env:APPS_GRPC_PORT}", "otlp/containers http ${env:APPS_DOCKER}:${env:APPS_HTTP_PORT}",
			"otlp/machine grpc 127.0.0.1:${env:APPS_GRPC_PORT}", "otlp/machine http 127.0.0.1:${env:APPS_HTTP_PORT}"},
	} {
		c, content := settingsOf(t, Collect{Logs: LogsOff, Apps: true}, ConfigPart{Apps: true, Bridge: bridge})
		if got := endpoints(c); !slices.Equal(got, want) {
			t.Errorf("有网桥 = %t：开了 %q", bridge, got)
		}
		stored := 0.0
		for _, signal := range []string{"traces", "metrics", "logs"} {
			p := c.Service.Pipelines[signal]
			if len(p.Receivers) != len(c.Receivers) || len(p.Exporters) != 1 || p.Exporters[0] != "otlp_http/"+signal || p.Processors[len(p.Processors)-1] != "batch/"+signal {
				t.Errorf("%s：%+v", signal, p)
			}
			e := c.Exporters[p.Exporters[0]]
			if e.Endpoint != "${env:ATLHYPER_TO}/ingest/apps" || e.Queue["storage"] != "file_storage" || e.Queue["batch"] != nil {
				t.Errorf("%s 送到 %q，排队 %v", signal, e.Endpoint, e.Queue)
			}
			stored += e.Queue["queue_size"].(float64)
		}
		if len(c.Exporters) != 3 || len(c.Service.Pipelines) != 3 || stored != maxStoredApps {
			t.Errorf("%d 个出口、%d 条管道，一共存 %v", len(c.Exporters), len(c.Service.Pipelines), stored)
		}
		if c.Extensions["file_storage"]["directory"] != appsStateDir || !strings.Contains(string(InstallScript()), "APPS_STATE="+appsStateDir+"\n") {
			t.Errorf("存在 %v，与脚本说的不是同一个目录", c.Extensions["file_storage"]["directory"])
		}
		for _, name := range []string{"APPS_HTTP_PORT", "APPS_GRPC_PORT", "APPS_DOCKER"} {
			if strings.Contains(content, name) && !strings.Contains(string(InstallScript()), name+"=") {
				t.Errorf("脚本没有给 %s", name)
			}
		}
	}
}

// 没有选应用的，机器自己的那几份配置与以前一字不差
func TestCollectorConfig_AppsApart(t *testing.T) {
	for _, part := range []ConfigPart{{}, {Docker: true}, {NoJournal: true}} {
		without, with := Collect{Logs: LogsAll, Docker: true, Files: []string{"/var/log/a.log"}}, Collect{Logs: LogsAll, Docker: true, Files: []string{"/var/log/a.log"}, Apps: true}
		_, a := settingsOf(t, without, part)
		_, b := settingsOf(t, with, part)
		if a != b || strings.Contains(a, "otlp/") || strings.Contains(a, "/apps") {
			t.Errorf("%+v：选不选应用，机器自己的那一份变了", part)
		}
	}
}
