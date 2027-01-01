package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const repoRoot = "../.."

func TestNeedsOf(t *testing.T) {
	const (
		agent   = "./atlhyper_agent"
		master  = "./atlhyper_master"
		sim     = "./atlhyper_master/scenarios"
		sustain = "./atlhyper_master/detect/aiops/sustained"
		sqlite  = "./atlhyper_master/store/database/sqlite"
		wiring  = "./atlhyper_master/wiring"
	)
	for name, c := range map[string]struct {
		files   []string
		heavy   []string
		race    []string
		browser bool
	}{
		"什么都没改":        {},
		"只改页面":         {files: []string{"atlhyper_web/src/app/page.tsx"}, browser: true},
		"只改页面的单测":      {files: []string{"atlhyper_web/src/lib/a.test.ts"}},
		"接口规格":         {files: []string{"api/openapi.yaml"}, browser: true},
		"检测":           {files: []string{"atlhyper_master/detect/aiops/core/risk.go"}, heavy: []string{sim}, race: []string{"./atlhyper_master/detect/aiops/core"}},
		"别的包自己的测试":     {files: []string{"atlhyper_master/detect/aiops/core/tick_test.go"}, race: []string{"./atlhyper_master/detect/aiops/core"}},
		"模拟集群的考题与基准":   {files: []string{"atlhyper_master/scenarios/detection_run_test.go", "atlhyper_master/scenarios/testdata/snapshot_flow.golden"}, heavy: []string{sim}, race: []string{sim}},
		"通知的模板":        {files: []string{"atlhyper_master/notify/template/templates/alert_x.tmpl"}, heavy: []string{sim}},
		"流量模拟引用的包":     {files: []string{"atlhyper_master/detect/aiops/sustained/x.go"}, heavy: []string{sustain, sim}, race: []string{sustain}},
		"表结构":          {files: []string{"atlhyper_master/store/database/sqlite/schema/99999_x.sql"}, heavy: []string{sim, sqlite}},
		"只改接口的处理":      {files: []string{"atlhyper_master/api/gateway/handler/observe/x.go"}, race: []string{"./atlhyper_master/api/gateway/handler/observe"}},
		"主控给网页的那一层":    {files: []string{"atlhyper_master/api/webui/x.go"}, race: []string{"./atlhyper_master/api/webui"}, browser: true},
		"主控怎么装起来":      {files: []string{"atlhyper_master/master.go"}, race: []string{master}, browser: true},
		"主控启动时接线的子包":   {files: []string{"atlhyper_master/wiring/entry_paths.go"}, heavy: []string{sim}, race: []string{master, sim, wiring}, browser: true},
		"接线的子包自己的测试":   {files: []string{"atlhyper_master/wiring/main_database_test.go"}, race: []string{wiring}},
		"公用的包":         {files: []string{"common/logger/x.go"}, heavy: []string{agent, sustain, sim, sqlite}, race: []string{"./common/logger"}, browser: true},
		"换了依赖":         {files: []string{"go.sum"}, heavy: []string{agent, sustain, sim, sqlite}, browser: true},
		"整个删掉的包归上一层":   {files: []string{"atlhyper_master/no_such_package/x.go"}, heavy: []string{sim}},
		"没见过的顶层目录当成有关": {files: []string{"something_new/x.yaml"}, browser: true},
		"每台机器上的 Agent": {files: []string{"atlhyper_agent/diskhealth/find.go", "cmd/atlhyper_agent/main.go"}, heavy: []string{agent}, race: []string{"./atlhyper_agent/diskhealth", "./cmd/atlhyper_agent"}},
		"Agent、安装包、文档": {files: []string{"atlhyper_agent/config/x.go", "deploy/helm/atlhyper/values.yaml", "docs/static/readme/README_zh.md", "README.md"}, heavy: []string{agent}, race: []string{"./atlhyper_agent/config"}},
	} {
		t.Run(name, func(t *testing.T) {
			needs, err := needsOf(repoRoot, c.files)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string][]string{"heavy": c.heavy, "race": c.race, "replay": nil, "browser": nil}
			if slices.Contains(c.heavy, sim) {
				want["replay"] = []string{"yes"}
			}
			if c.browser {
				want["browser"] = []string{"yes"}
			}
			if len(needs) != len(want) {
				t.Fatalf("得到 %d 样，应为 %d 样", len(needs), len(want))
			}
			for _, n := range needs {
				if !slices.Equal(n.what, want[n.kind]) || n.why == "" {
					t.Errorf("%s = %v（%s），应为 %v", n.kind, n.what, n.why, want[n.kind])
				}
			}
		})
	}
}

// 浏览器测试只起主控：别的程序（自己的目录与 cmd 里的入口）都要写进「碰不到页面」的名单，漏了的话只改它也要跑全部浏览器测试
func TestFarFromPages_HasEveryOtherProgram(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join(repoRoot, "cmd"))
	if err != nil || len(entries) < 2 {
		t.Fatalf("cmd 下的程序：%v %v", entries, err)
	}
	for _, e := range entries {
		if e.Name() == "atlhyper_master" {
			continue
		}
		for _, dir := range []string{e.Name(), "cmd/" + e.Name()} {
			if !under(dir, farFromPages) {
				t.Errorf("名单里没有 %s", dir)
			}
		}
	}
}

// 说「模拟集群走不到」的几个目录，检测到通知那条路上的包一个都没有引用。哪天引用了，就要从名单里拿掉
func TestFarFromSimulations_NotOnThePath(t *testing.T) {
	path := []string{"intake/processor", "shared/aiops", "shared/severity", "shared/subject", "detect/aiops/...", "investigate/investigation", "investigate/nextstep", "detect/alertcond", "notify/...", "changes/releasecompare", "changes/record",
		"resolve/actions", "intake/datahub/...", "intake/persist", "detect/platformhealth", "detect/datagap/nodeagents", "detect/datagap/telemetrygap"}
	args := []string{"list", "-deps"}
	for _, p := range path {
		args = append(args, "./atlhyper_master/"+p)
	}
	cmd := exec.Command("go", append(args, "./tools/bigcluster/world", "./tools/bigcluster/telemetry", "./tools/bigcluster/agentside")...)
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	used := mapped(strings.Fields(string(out)), func(p string) string { return strings.TrimPrefix(p, "AtlHyper/") })
	if !slices.Contains(used, "atlhyper_master/detect/aiops/statemachine") {
		t.Fatal("列出来的包里没有状态机：这个核对没在看真的那条路")
	}
	for _, p := range used {
		if under(p, farFromSimulations) {
			t.Errorf("检测那条路引用了 %s，它不能算「模拟集群走不到」", p)
		}
	}
	for _, dir := range slices.Concat(farFromSimulations, pageSide) {
		if !hasGoFiles(filepath.Join(repoRoot, dir), ".go") {
			t.Errorf("名单里的 %s 已经没有了", dir)
		}
	}
}
