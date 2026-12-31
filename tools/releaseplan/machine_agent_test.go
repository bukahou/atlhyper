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

// 发布不等 Mac 机器：发布的流水线里一个任务都不在 Mac 上跑，挑现成的那一步没有成也不算这次没有成；挑一次，两个架构带同一份
func TestRelease_DoesNotWaitForMacs(t *testing.T) {
	jobs, _, raw := readGate(t, "release.yml")
	for name, job := range jobs {
		if job.RunsOn != "" && !strings.Contains(job.RunsOn, "ubuntu") {
			t.Errorf("%s 在 %s 上跑：排不到机器时，别的改动也发不出去", name, job.RunsOn)
		}
	}
	pick, _, ok := strings.Cut(raw[strings.Index(raw, "\n      - name: Pick the agent for Macs\n")+1:], "\n\n")
	if !ok || !strings.Contains(pick, "\n        continue-on-error: true\n") || !strings.Contains(pick, "tools/agentrelease/pick-mac.sh ") || strings.Count(raw, "pick-mac.sh") != 1 {
		t.Errorf("挑的那一步：%s", pick)
	}
	w, _ := readWorkflow(t)
	build := w.step(t, "build", "Build & push by digest")
	args, _ := build.With["build-args"].(string)
	contexts, _ := build.With["build-contexts"].(string)
	for _, want := range []string{"format('MAC_COMMIT={0}', needs.plan.outputs.mac_commit)", "format('MAC_SHA256={0}', needs.plan.outputs.mac_sha256)"} {
		if !strings.Contains(args, want) {
			t.Errorf("没有把 %s 交给构建", want)
		}
	}
	if !strings.Contains(contexts, "needs.plan.outputs.mac_commit != '' && format('mac-agent={0}/mac-agent', runner.temp)") {
		t.Errorf("没有放进 Mac 那一份，或没有挑到时也要放：%q", contexts)
	}
	if up, down := w.step(t, "plan", "Hand over the agent for Macs").With["name"], w.step(t, "build", "Take the agent for Macs").With["name"]; up == nil || up != down {
		t.Errorf("交出去的是 %v，取的是 %v", up, down)
	}
}

// 在 Mac 上编的那个任务里没有发布用的私钥；要留到发布的那一份，每一步都过了才留，别人的合并请求来的不留
func TestGate_KeepsTheMacAgent(t *testing.T) {
	jobs, _, raw := readGate(t, "test.yml")
	if strings.Contains(raw, "secrets.") {
		t.Error("门禁里不能有任何凭证")
	}
	steps, kept := jobs["mac-install"].Steps, -1
	for i, s := range steps {
		if s.With["name"] == "mac-agent" {
			kept = i
			if s.If != "github.event_name != 'pull_request' && !inputs.steps" || s.With["retention-days"] != 90.0 && s.With["retention-days"] != int64(90) {
				t.Errorf("什么时候留、留多久：%q %v", s.If, s.With["retention-days"])
			}
		}
		if strings.Contains(s.Run, "./tools/realmac ") && kept >= 0 {
			t.Error("还没有试过就留下了")
		}
	}
	if kept < 0 {
		t.Fatal("没有留下来")
	}
	if first := steps[2].Run; !strings.HasPrefix(first, "tools/agentrelease/build-mac.sh \"mac-${GITHUB_SHA::7}\" ") {
		t.Errorf("要留的那一份要最先编，仓里还什么都没有改：%q", first)
	}
}

// 给 Mac 的那一份放进镜像：先对校验和、看程序自己写着的，对了才写说明、签名；说明里的版本与时刻是它自己的
func TestControllerImage_ChecksTheMacAgentBeforeSigning(t *testing.T) {
	b, err := os.ReadFile("../../deploy/docker/Dockerfile.controller")
	if err != nil {
		t.Fatal(err)
	}
	_, step, ok := strings.Cut(string(b), "\nARG MAC_COMMIT=\nARG MAC_SHA256=\nRUN --mount=type=bind,from=mac-agent,")
	if !ok || !strings.Contains(string(b), "\nFROM scratch AS mac-agent\n") {
		t.Fatal("放给 Mac 的那一份的那一步换了写法")
	}
	last := -1
	for _, want := range []string{"|| exit 0;", `echo "$MAC_SHA256  /mac-agent/$name.gz" | sha256sum -c -;`, `"vcs.revision=$MAC_COMMIT" vcs.modified=false;`, `describe -version "$(said version)" -built "$(said built)" -os darwin -arch arm64 -key-file `} {
		at := strings.Index(step, want)
		if at <= last {
			t.Errorf("缺这一样，或先后不对：%s", want)
		}
		last = max(at, last)
	}
}
