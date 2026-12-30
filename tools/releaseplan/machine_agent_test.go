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
	if content := string(b); strings.Count(content, secret) != 1 || !strings.Contains(content, "\nARG SIGNED=\nRUN "+secret+" if [ -n \"$BUILT\" ]; then ") {
		t.Error("私钥只能交给写发布说明的那一步；它前面要有 SIGNED，不然加上私钥之后还用着没有签名的缓存")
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
