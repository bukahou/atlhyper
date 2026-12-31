package releaseplan

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

// 主控的镜像带着外面的机器用的程序，两种架构都有。它用到的目录：镜像里编它的那一段都拿了（少拿一个就编不过），
// 改了哪一个主控都重新构建（少写一个，机器下载到的就是旧的）
func TestControllerImage_CarriesTheMachineAgent(t *testing.T) {
	b, err := os.ReadFile("../../deploy/docker/Dockerfile.controller")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(b), " AS machine-agent\n")
	stage, after, ok2 := strings.Cut(rest, "\nFROM ")
	if !ok || !ok2 {
		t.Fatal("没有编外面的机器用的程序的那一段")
	}
	for _, arch := range []string{"amd64", "arm64"} {
		for _, want := range []string{"\nENV GOARCH=" + arch + "\nRUN --mount=type=cache,target=/root/.cache/go-build go build -tags remove_all_sd -ldflags=", "-o /machine-agent/atlhyper-agent-linux-" + arch + " ./cmd/atlhyper_agent && gzip -9 /machine-agent/atlhyper-agent-linux-" + arch + "\n"} {
			if !strings.Contains(stage, want) {
				t.Errorf("%s：那一段缺 %q", arch, want)
			}
		}
	}
	if strings.Count(stage, "buildinfo.version=${VERSION}") != 2 || strings.Count(stage, "buildinfo.built=${BUILT}") != 2 {
		t.Error("两份都要写上与主控一样的版本、是什么时候的")
	}
	if runtime := after[strings.LastIndex(after, "\nFROM "):]; !strings.Contains(runtime, "\nCOPY --from=machine-agent /machine-agent ./machine-agent\n") {
		t.Error("镜像里没有放进它")
	}

	var filters map[string][]any
	w, _ := readWorkflow(t)
	raw, _ := w.step(t, "plan", "Path filter").With["filters"].(string)
	if err := yaml.Unmarshal([]byte(raw), &filters); err != nil {
		t.Fatal(err)
	}
	var watched []string
	for _, entry := range filters["controller"] {
		switch entry := entry.(type) {
		case string:
			watched = append(watched, entry)
		case []any: // 引用的 shared
			for _, one := range entry {
				watched = append(watched, one.(string))
			}
		}
	}
	list := exec.Command("go", "list", "-deps", "-tags", "remove_all_sd", "./cmd/atlhyper_agent")
	list.Dir = "../.."
	out, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	needed := 0
	for path := range strings.Lines(string(out)) {
		path, own := strings.CutPrefix(strings.TrimSpace(path), "AtlHyper/")
		if !own {
			continue
		}
		needed++
		dir, _, _ := strings.Cut(path, "/")
		if dir == "cmd" {
			dir = path
		}
		if !strings.Contains(stage, "\nCOPY "+dir+"/ "+dir+"/\n") {
			t.Errorf("它用到 %s，编它的那一段没有拿", dir)
		}
		if !slices.Contains(watched, dir+"/**") {
			t.Errorf("改了 %s 没有重新构建主控", dir)
		}
	}
	if needed < 10 {
		t.Errorf("只数到 %d 个包", needed)
	}
}

// 签名用的私钥只在写发布说明那一步看得到；流水线把它与「有没有」都交过去，没有时照常构建
func TestControllerImage_SigningKeyStaysOut(t *testing.T) {
	b, err := os.ReadFile("../../deploy/docker/Dockerfile.controller")
	if err != nil {
		t.Fatal(err)
	}
	const secret = "--mount=type=secret,id=agent_signing_key"
	if content := string(b); strings.Count(content, secret) != 2 || !strings.Contains(content, "\nARG SIGNED=\nRUN "+secret+" if [ -n \"$BUILT\" ]; then ") ||
		!strings.Contains(content, "\nRUN --mount=type=bind,from=mac-agent,target=/mac-agent "+secret+" set -e;") {
		t.Error("私钥只能交给写发布说明的那两步（Linux 的、Mac 的）；它前面要有 SIGNED，不然加上私钥之后还用着没有签名的缓存")
	}
	w, raw := readWorkflow(t)
	step := w.step(t, "build", "Build & push by digest")
	if envs, _ := step.With["secret-envs"].(string); !strings.Contains(envs, "agent_signing_key=AGENT_SIGNING_KEY") {
		t.Errorf("没有把私钥交给构建：%q", envs)
	}
	args, _ := step.With["build-args"].(string)
	for _, want := range []string{"BUILT={0}', steps.sha.outputs.built", "SIGNED={0}', secrets.AGENT_SIGNING_KEY != ''"} {
		if !strings.Contains(args, want) {
			t.Errorf("构建参数里没有 %s", want)
		}
	}
	if strings.Contains(args, "secrets.AGENT_SIGNING_KEY)") || strings.Contains(string(raw), "echo \"${{ secrets") {
		t.Error("私钥不能写进构建参数、不能打出来：构建参数会留在镜像里")
	}
}

// Mac 用的那一份在 Mac 上编、在构建主控镜像时签名：编它的机器上没有私钥；主控的两遍构建用的是同样的参数，不然第二遍要从头来；
// 编它的没有成，拿不到，镜像就不出，发布也不会有
func TestRelease_MacAgent(t *testing.T) {
	w, _ := readWorkflow(t)
	jobs, _, _ := readGate(t, "release.yml")
	mac := jobs["mac-agent"]
	if mac.RunsOn != "macos-26" || mac.If != "contains(needs.plan.outputs.services, 'controller')" || !mac.runs("tools/agentrelease/build-mac.sh ") {
		t.Errorf("编 Mac 用的那一份：%+v", mac)
	}
	b, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(b), "\n  mac-agent:\n")
	section, _, ok2 := strings.Cut(rest, "\n  build:\n")
	if !ok || !ok2 || strings.Contains(section, "secrets.") {
		t.Error("编 Mac 用的那一份的任务里不能有任何凭证")
	}

	first, second := w.step(t, "build", "Build what does not need the agent for Macs"), w.step(t, "build", "Build & push by digest")
	controller := func(text any) string { // 第二遍两个组件共用一步：换成主控时的样子
		s, _ := text.(string)
		for from, to := range map[string]string{
			"${{ matrix.service == 'controller' && format('BUILT={0}', steps.sha.outputs.built) || '' }}":          "BUILT=${{ steps.sha.outputs.built }}",
			"${{ matrix.service == 'controller' && format('SIGNED={0}', secrets.AGENT_SIGNING_KEY != '') || '' }}": "SIGNED=${{ secrets.AGENT_SIGNING_KEY != '' }}",
			"${{ matrix.service == 'controller' && 'agent_signing_key=AGENT_SIGNING_KEY' || '' }}":                 "agent_signing_key=AGENT_SIGNING_KEY",
			"${{ matrix.service == 'controller' && format('mac-agent={0}/mac-agent', runner.temp) || '' }}":        "mac-agent=${{ runner.temp }}/mac-agent",
			"${{ matrix.service }}": "controller",
		} {
			s = strings.ReplaceAll(s, from, to)
		}
		return s
	}
	for _, key := range []string{"context", "file", "build-args", "secret-envs", "platforms", "labels", "cache-from"} {
		if first.With[key] == nil || controller(first.With[key]) != controller(second.With[key]) {
			t.Errorf("两遍构建的 %s 不一样：\n%v\n%v", key, first.With[key], controller(second.With[key]))
		}
	}
	if first.With["outputs"] != "type=cacheonly" || first.With["build-contexts"] != nil {
		t.Error("第一遍不等 Mac 那一份，也不往外推")
	}
	if got := controller(second.With["build-contexts"]); got != "mac-agent=${{ runner.temp }}/mac-agent" {
		t.Errorf("第二遍没有放进 Mac 那一份：%q", got)
	}
	var names []string
	for _, s := range w.Jobs["build"].Steps {
		names = append(names, s.Name)
	}
	wait := w.step(t, "build", "Wait for the agent for Macs")
	if !strings.Contains(wait.Run, `wait_artifact.sh mac-agent "agent for Macs" "$RUNNER_TEMP/mac-agent"`) ||
		slices.Index(names, first.Name) > slices.Index(names, wait.Name) || slices.Index(names, wait.Name) > slices.Index(names, second.Name) {
		t.Errorf("要夹在两遍中间等：%q %q", wait.Run, names)
	}
	if name := w.step(t, "mac-agent", "Upload").With["name"]; name != "mac-agent" {
		t.Errorf("交出来的叫 %v，等的是 mac-agent", name)
	}
	if !strings.Contains(string(b), "\n    name: agent for Macs\n") || jobs["build"].Permissions["actions"] != "read" {
		t.Error("等的那个任务换了名字，或没有权限看它怎样了")
	}
}

// 等另一个任务交东西：交出来了就拿；那个任务没有成当场失败，不等到时限；一直没有交的到时限也失败
func TestWaitArtifact(t *testing.T) {
	for name, tc := range map[string]struct {
		after, ended string
		ok           bool
		says         string
	}{
		"已经有了":      {"1", "", true, "拿到 mac-agent"},
		"过一会儿才有":    {"3", "", true, "拿到 mac-agent"},
		"刚说做完了还取不到": {"3", "success", true, "拿到 mac-agent"},
		"那个任务红了":    {"99", "failure", false, "没有成（failure）"},
		"那个任务没有跑":   {"99", "skipped", false, "没有成（skipped）"},
		"一直没有":      {"99", "", false, "还没有交出 mac-agent"},
	} {
		dir := t.TempDir()
		gh := `#!/bin/sh
case $1 in
  run) n=$(($(cat ` + dir + `/n 2>/dev/null || echo 0) + 1)); echo $n >` + dir + `/n; [ $n -ge ` + tc.after + ` ] || exit 1; mkdir -p ` + dir + `/got; echo x >` + dir + `/got/program ;;
  api) echo "` + tc.ended + `" ;;
esac
`
		if err := os.WriteFile(dir+"/gh", []byte(gh), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "./wait_artifact.sh", "mac-agent", "agent for Macs", dir+"/got")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "GITHUB_REPOSITORY=o/r", "GITHUB_RUN_ID=1", "GITHUB_RUN_ATTEMPT=1", "WAIT_EVERY=0.1", "WAIT_MOST=1")
		out, err := cmd.CombinedOutput()
		if (err == nil) != tc.ok || !strings.Contains(string(out), tc.says) {
			t.Errorf("%s：%v\n%s", name, err, out)
		}
	}
}
