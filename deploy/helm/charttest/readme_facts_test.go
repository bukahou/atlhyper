package charttest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

var (
	backticked    = regexp.MustCompile("`([^`]+)`")
	kubeVersionIn = regexp.MustCompile(`(?m)^kubeVersion: ">=(\d+\.\d+)\.`)
	objectInShell = regexp.MustCompile(`\b(deployment|statefulset|daemonset|svc|secret|pvc|pod)[/ ](atlhyper-[a-z0-9-]+|data-[a-z0-9-]+)`)
	containerFlag = regexp.MustCompile(`\b(?:logs|exec)(?: -it?)* (\S+) -c (\S+)`)
)

// tableRows 第一格以 firstCell 开头的那张表：表头之后的每一行切成几格
func tableRows(t *testing.T, path, firstCell string) [][]string {
	t.Helper()
	var rows [][]string
	inTable := false
	for _, line := range strings.Split(installSection(t, path), "\n") {
		if !strings.HasPrefix(line, "|") {
			inTable = false
			continue
		}
		cells := strings.Split(strings.Trim(line, "| "), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		switch {
		case strings.HasPrefix(line, "| "+firstCell+" |"):
			inTable = true
		case inTable && !strings.HasPrefix(line, "|-"):
			rows = append(rows, cells)
		}
	}
	if len(rows) == 0 {
		t.Fatalf("%s 里没有第一格是 %q 的表", path, firstCell)
	}
	return rows
}

func names(cell string) (out []string) {
	for _, m := range backticked.FindAllStringSubmatch(cell, -1) {
		out = append(out, m[1])
	}
	return out
}

// README 说要的 K8s 版本就是安装包要的
func TestREADME_KubernetesVersion(t *testing.T) {
	chart, err := os.ReadFile(filepath.Join(chartDir, "Chart.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	version := kubeVersionIn.FindSubmatch(chart)
	if version == nil {
		t.Fatalf("Chart.yaml 里认不出 kubeVersion")
	}
	want := "Kubernetes " + string(version[1])
	for _, path := range readmes {
		section := installSection(t, path)
		if !strings.Contains(section, want) {
			t.Errorf("%s 没有写要 %s", path, want)
		}
	}
}

// 「装了什么」那张表就是装出来的：Pod 的名字、里面一直跑着的容器、用的卷与它的大小
func TestREADME_WhatIsInstalled(t *testing.T) {
	ms := mustRender(t, render{release: "atlhyper", cluster: newFakeCluster(t)})
	for _, path := range readmes {
		rows := map[string][]string{}
		for _, cells := range tableRows(t, path, "Pod") {
			rows[names(cells[0])[0]] = cells
		}
		workloads := 0
		for _, m := range ms {
			template := podTemplate(m.object)
			if template == nil {
				continue
			}
			workloads++
			pod := m.name + "-…"
			if m.kind == "StatefulSet" {
				pod = m.name + "-0"
			}
			cells := rows[pod]
			if len(cells) != 4 {
				t.Errorf("%s 的表里没有 %s：%v", path, pod, rows)
				continue
			}
			got, want := names(cells[2]), containerNames(longRunning(template.Spec))
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("%s：%s 里的容器写成 %v，装出来是 %v", path, pod, got, want)
			}
			volume := "-"
			for _, v := range template.Spec.Volumes {
				if v.PersistentVolumeClaim != nil {
					claim := get[*corev1.PersistentVolumeClaim](t, ms, "PersistentVolumeClaim", v.PersistentVolumeClaim.ClaimName)
					size := claim.Spec.Resources.Requests.Storage().Value() >> 30
					volume = fmt.Sprintf("`%s` %d GiB", claim.Name, size)
				}
			}
			if cells[3] != volume {
				t.Errorf("%s：%s 的卷写成 %q，装出来是 %q", path, pod, cells[3], volume)
			}
		}
		if len(rows) != workloads {
			t.Errorf("%s 的表有 %d 行，装出来 %d 种 Pod", path, len(rows), workloads)
		}
	}
}

// 「常用设置」那张表里的默认值就是 values.yaml 里的；没有默认值的写 -
func TestREADME_SettingDefaults(t *testing.T) {
	defaults := readValues(t, filepath.Join(chartDir, "values.yaml"))
	for path, head := range map[string]string{readmes[0]: "Value", readmes[1]: "设置", readmes[2]: "設定"} {
		for _, cells := range tableRows(t, path, head) {
			settings := names(cells[0])
			written := strings.FieldsFunc(cells[1], func(r rune) bool { return r == ',' || r == '、' })
			if len(settings) != len(written) {
				t.Errorf("%s：%s 有 %d 个设置、%d 个默认值", path, cells[0], len(settings), len(written))
				continue
			}
			for i, setting := range settings {
				want := defaultOf(defaults, setting)
				if got := strings.Trim(strings.TrimSpace(written[i]), "`"); got != want {
					t.Errorf("%s：%s 的默认值写成 %q，values.yaml 里是 %q", path, setting, got, want)
				}
			}
		}
	}
}

func defaultOf(values map[string]any, setting string) string {
	keys := strings.Split(setting, ".")
	for _, key := range keys[:len(keys)-1] {
		values, _ = values[key].(map[string]any)
	}
	if value := fmt.Sprint(values[keys[len(keys)-1]]); value != "" {
		return value
	}
	return "-"
}

// 命令里写到的对象与容器装出来都有。两样不是现在装出来的：还原时临时建的 Pod、自己建的 Secret；
// 从 v3 升级那一段里还有 v3 的 ClickHouse
func TestREADME_CommandsNameRealObjects(t *testing.T) {
	ms := mustRender(t, render{release: "atlhyper", cluster: newFakeCluster(t)})
	notFromChart := []string{"pod/atlhyper-restore", "secret/atlhyper-keys", "secret/atlhyper-middleware", "statefulset/atlhyper-clickhouse", "pod/atlhyper-clickhouse-0", "pvc/data-atlhyper-clickhouse-0"}
	kinds := map[string]string{"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet", "svc": "Service", "secret": "Secret", "pvc": "PersistentVolumeClaim", "pod": "StatefulSet"}
	for _, block := range codeBlock.FindAllStringSubmatch(installSection(t, readmes[0]), -1) {
		for _, m := range objectInShell.FindAllStringSubmatch(block[1], -1) {
			kind, name := kinds[m[1]], m[2]
			if m[1] == "pod" {
				name = strings.TrimSuffix(name, "-0")
			}
			if ms.find(kind, name) == nil && !slices.Contains(notFromChart, m[1]+"/"+m[2]) {
				t.Errorf("命令里的 %s/%s 装出来没有", m[1], m[2])
			}
		}
		for _, m := range containerFlag.FindAllStringSubmatch(block[1], -1) {
			component := "agent" // 名字的后一半是随机的，README 里写 <agent-pod>
			if strings.HasPrefix(m[1], "atlhyper-station-") {
				component = "station"
			}
			containerOf(t, ms, component, m[2])
		}
	}
}

// 每台节点的 Agent 占的端口、Station 收不了时攒多久，README 写的就是装出来的
func TestREADME_AgentPortsAndBuffer(t *testing.T) {
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	var ports []string
	for _, c := range agentOf(t, ms).Containers {
		for _, p := range c.Ports {
			ports = append(ports, fmt.Sprint(p.HostPort))
		}
	}
	minutes, ok := strings.CutSuffix(containerEnv(t, ms, "agent", "agent")["AGENT_BUFFER"], "m")
	if !ok || len(ports) != 4 {
		t.Fatalf("攒多久 %q、端口 %v：这条测试的认法过时了", minutes, ports)
	}
	for path, buffer := range map[string]string{readmes[0]: minutes + " minutes", readmes[1]: minutes + " 分钟", readmes[2]: minutes + " 分"} {
		section := installSection(t, path)
		for _, want := range append([]string{buffer}, ports...) {
			if !strings.Contains(section, want) {
				t.Errorf("%s 没有写 %q", path, want)
			}
		}
	}
}

// Station 起到哪一步看 Pod 的状态 Init:<第几个>/<共几个>（从 0 数）：README 写的就是现在的次序与个数。
// 只写要等的那一个（有启动探针的）：别的一起来就算，看不到停在那里
func TestREADME_StationStartupStatus(t *testing.T) {
	starting := stationOf(t, mustRender(t, render{cluster: newFakeCluster(t)})).Spec.Template.Spec.InitContainers
	for i, c := range starting {
		want := fmt.Sprintf("`Init:%d/%d`", i, len(starting))
		for _, path := range readmes {
			if said := strings.Contains(installSection(t, path), want); said != (c.StartupProbe != nil) {
				t.Errorf("%s 写了等 %s 时的状态 %s = %v", path, c.Name, want, said)
			}
		}
	}
}
