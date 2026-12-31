package machineconfig

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"AtlHyper/model_v3/machine"
)

var here = Here{Master: "https://atlhyper.example.com", Token: "atlm_x$y", Runs: "/runs/*", NamedFiles: "/var/lib/atlhyper-machine/named", Journal: true, DockerRoot: "/var/lib/docker", DockerSocket: DockerSocket, AppsHTTP: 14318, AppsGRPC: 14317, Bridge: "172.17.0.1"}

func read(t *testing.T, content []byte, err error) collectorConfig {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var c collectorConfig
	if err := yaml.Unmarshal(content, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// stored 磁盘上留着东西的几个部件与它们的设置：文件按部件的名字起名，设置决定里面的读不读得回来
func stored(c collectorConfig) map[string]any {
	out := map[string]any{"directory": c.Extensions["file_storage"].(map[string]any)["directory"]}
	for id, exporter := range c.Exporters {
		settings := maps.Clone(exporter.(map[string]any))
		delete(settings, "endpoint")
		delete(settings, "headers")
		out[id] = settings
	}
	for id, receiver := range c.Receivers {
		if settings := receiver.(map[string]any); settings["storage"] != nil {
			settings = maps.Clone(settings)
			if id == ReceiverFiles { // 读到哪了按内容的开头认，从哪个目录读、路径怎么写、不认得的从哪里读起都不影响
				for _, name := range []string{"include", "operators", "start_at"} {
					delete(settings, name)
				}
				if settings["fingerprint_size"] == nil {
					settings["fingerprint_size"] = float64(1000) // 不写时就是这么多
				}
			}
			out[id] = settings
		}
	}
	return out
}

// 早先装着的机器换成现在的程序：没有送完的、日志读到哪了，都在原来的目录、原来的部件名下面，接着用
func TestAgent_PicksUpWhatOfficialProgramsLeft(t *testing.T) {
	plan := machine.Plan{Revision: "r1", Logs: machine.LogsWarning, Docker: true, Apps: true, Files: []string{"/var/log/a.log", "/srv/$x/*.log"}}
	official := func(part OfficialPart) collectorConfig {
		content, err := RenderOfficial(plan, part)
		return read(t, []byte(strings.ReplaceAll(string(content), "${env:DOCKER_ROOT}", "/var/lib/docker")), err)
	}
	for name, pair := range map[string][2]collectorConfig{
		"机器自己的":  {official(OfficialPart{}), read2(t, func() ([]byte, error) { return here.Machine(plan) })},
		"Docker": {official(OfficialPart{Docker: true}), read2(t, here.Docker)},
		"应用":     {official(OfficialPart{Apps: true, Bridge: true}), read2(t, here.Apps)},
	} {
		before, now := stored(pair[0]), stored(pair[1])
		if len(before) < 3 || !reflect.DeepEqual(before, now) {
			t.Errorf("%s：\n原来 %v\n现在 %v", name, before, now)
		}
	}
}

func read2(t *testing.T, render func() ([]byte, error)) collectorConfig {
	t.Helper()
	content, err := render()
	return read(t, content, err)
}

// 各块让出来的先后：应用最先、机器自己的指标最后，都在整个服务的上限里面
func TestAgent_WhoGivesWayFirst(t *testing.T) {
	line := func(m memoryLimit) int { return m.limit - m.spike }
	if order := []int{line(memoryApps), line(memoryDocker), line(memoryLogs), line(memoryMetrics), ServiceMemoryMiB - 50}; !slices.IsSorted(order) || len(slices.Compact(order)) != 5 {
		t.Errorf("从用到多少起不收：%v", order)
	}
	c := read2(t, func() ([]byte, error) { return here.Machine(machine.Plan{Revision: "r1", Logs: machine.LogsAll}) })
	off := read2(t, func() ([]byte, error) { return here.Machine(machine.Plan{Revision: "r1", NoPrograms: true}) })
	for id, want := range map[string]any{ReceiverHardware: true, ReceiverScripts: nil} {
		if got := off.Receivers[id].(map[string]any)["skip_programs"]; got != want || c.Receivers[id].(map[string]any)["skip_programs"] != nil {
			t.Errorf("%s：关着时 %v，要 %v；开着时不写", id, got, want)
		}
	}
	first := func(pipeline string) any {
		return c.Service["pipelines"].(map[string]any)[pipeline].(map[string]any)["processors"].([]any)[0]
	}
	if first("metrics") != "memory_limiter" || first("logs") != "memory_limiter/logs" {
		t.Errorf("指标与日志各用各的线：%v %v", first("metrics"), first("logs"))
	}
	limits := func(id string) any { return c.Processors[id].(map[string]any)["limit_mib"] }
	if limits("memory_limiter") != float64(memoryMetrics.limit) || limits("memory_limiter/logs") != float64(memoryLogs.limit) {
		t.Errorf("%v", c.Processors)
	}
}

// 收应用的只听本机与 Docker 的网桥，两种协议都过限着同时收几个的那个部件；没有网桥时只听本机
func TestAgent_AppsListen(t *testing.T) {
	alone := here
	alone.Bridge = ""
	for _, h := range []Here{here, alone} {
		c := read2(t, h.Apps)
		var listening []string
		for _, receiver := range c.Receivers {
			for _, protocol := range receiver.(map[string]any)["protocols"].(map[string]any) {
				settings := protocol.(map[string]any)
				listening = append(listening, settings["endpoint"].(string))
				if !reflect.DeepEqual(settings["middlewares"], []any{map[string]any{"id": IntakeLimit}}) {
					t.Errorf("没有限着：%v", settings)
				}
			}
		}
		slices.Sort(listening)
		want := []string{"127.0.0.1:14317", "127.0.0.1:14318"}
		if h.Bridge != "" {
			want = append(want, "172.17.0.1:14317", "172.17.0.1:14318")
		}
		if !slices.Equal(listening, want) {
			t.Errorf("听在 %q，要 %q", listening, want)
		}
	}
}

// 令牌、路径里的 $ 不当成变量；没有要收日志、读不了系统日志时不写那几个部件
func TestAgent_Machine(t *testing.T) {
	c := read2(t, func() ([]byte, error) {
		return here.Machine(machine.Plan{Revision: "r1", Logs: machine.LogsAll, Files: []string{"/srv/$x/*.log"}})
	})
	if got := c.Exporters["otlp_http"].(map[string]any)["headers"].(map[string]any)["Authorization"]; got != "Bearer atlm_x$$y" {
		t.Errorf("令牌 %v", got)
	}
	files := c.Receivers[ReceiverFiles].(map[string]any)
	if got := files["include"]; !reflect.DeepEqual(got, []any{here.NamedFiles + "/**"}) { // ⛔ 主控说的路径不直接给接收器
		t.Errorf("点名的文件从 %v 读", got)
	}
	noJournal := here
	noJournal.Journal = false
	for name, tc := range map[string]struct {
		h    Here
		plan machine.Plan
	}{"不收": {here, machine.Plan{Revision: "r1", Logs: machine.LogsOff}}, "读不了": {noJournal, machine.Plan{Revision: "r1", Logs: machine.LogsAll}}} {
		c := read2(t, func() ([]byte, error) { return tc.h.Machine(tc.plan) })
		if len(c.Receivers) != 2 || len(c.Exporters) != 1 {
			t.Errorf("%s：%v", name, c.Receivers)
		}
	}
}

// 库里整理文件与看文件多大之间没有锁，只有起来先整理那一次才会同时发生：我们自己的程序不开。官方程序的配置照旧
func TestAgent_DoesNotCompactOnStart(t *testing.T) {
	compaction := func(c collectorConfig) map[string]any {
		return c.Extensions["file_storage"].(map[string]any)["compaction"].(map[string]any)
	}
	for name, render := range map[string]func() ([]byte, error){
		"机器自己的": func() ([]byte, error) { return here.Machine(machine.Plan{Revision: "r1", Logs: machine.LogsAll}) }, "Docker": here.Docker, "应用": here.Apps,
	} {
		if got := compaction(read2(t, render)); got["on_start"] != nil || got["on_rebound"] != true {
			t.Errorf("%s：%v", name, got)
		}
	}
	content, err := RenderOfficial(machine.Plan{Revision: "r1", Logs: machine.LogsOff}, OfficialPart{})
	if got := compaction(read(t, content, err)); got["on_start"] != true {
		t.Errorf("官方程序的：%v", got)
	}
}
