package releaseplan

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const placeLinux = `RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=bind,from=linux-agent,target=/linux-agent \
    tools/agentrelease/place-linux.sh %s /linux-agent "$LINUX_AGENTS" "$VERSION" "$COMMIT" "$BUILT" `

// 两份镜像里的 Agent 都经同一个脚本放：交进来的核对，没有交的当场编；编的办法只写在一处
func TestImages_PlaceTheLinuxAgent(t *testing.T) {
	for component, want := range map[string][]string{
		"controller": {fmt.Sprintf(placeLinux, "amd64") + "/machine-agent\n", fmt.Sprintf(placeLinux, "arm64") + "/machine-agent\n"},
		"station":    {fmt.Sprintf(placeLinux, `"$TARGETARCH"`) + "/agent && "},
	} {
		b, err := os.ReadFile("../../deploy/docker/Dockerfile." + component)
		if err != nil {
			t.Fatal(err)
		}
		content := string(b)
		for _, step := range want {
			if strings.Count(content, step) != 1 {
				t.Errorf("%s 里没有这一步：%s", component, step)
			}
		}
		if n := strings.Count(content, "tools/agentrelease/place-linux.sh "); n != len(want) {
			t.Errorf("%s 里放了 %d 次", component, n)
		}
		if !strings.Contains(content, "\nFROM scratch AS linux-agent\n") || !strings.Contains(content, "\nARG BUILT=\n") || !strings.Contains(content, "\nARG LINUX_AGENTS=\n") {
			t.Errorf("%s：没有交进来时要照样构建得出", component)
		}
		if strings.Contains(content, " ./cmd/atlhyper_agent") {
			t.Errorf("%s 里另写了一处怎么编 Agent", component)
		}
	}
	b, err := os.ReadFile("../agentrelease/build-linux.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\nexport CGO_ENABLED=0 GOOS=linux GOARCH=\"$arch\"\n", "\ngo build -tags remove_all_sd ", "buildinfo.version=$version ", "buildinfo.commit=$commit ", "buildinfo.built=$built\"", " ./cmd/atlhyper_agent\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("build-linux.sh 里没有 %q", want)
		}
	}
}

// 发布的流水线把编好的交对了：两种架构各在自己的机器上编，交出去与取回来的是同一个名字，校验和一起交，构建镜像的等它们编完
func TestLinuxAgents_HandedOver(t *testing.T) {
	release, _, _ := readGate(t, "release.yml")
	makes, takes := release["agents"], release["build"]
	if arch := fmt.Sprint(makes.Strategy.Matrix["arch"]); arch != "[amd64 arm64]" || makes.RunsOn != eachArch {
		t.Errorf("在 %s 上编 %s", makes.RunsOn, arch)
	}
	if !makes.runs(`tools/agentrelease/build-linux.sh ${{ matrix.arch }} "$VERSION-${GITHUB_SHA::7}" "$GITHUB_SHA" "$(git show --no-patch --format=%ct HEAD)" "$RUNNER_TEMP/agent"`) {
		t.Error("编的那一步换了写法")
	}
	for _, arch := range []string{"amd64", "arm64"} {
		if makes.Outputs[arch] != "${{ steps.build.outputs."+arch+" }}" {
			t.Errorf("没有交 %s 的校验和", arch)
		}
	}
	var up, down any
	for _, s := range makes.Steps {
		if strings.HasPrefix(s.Uses, "actions/upload-artifact@") {
			up = s.With["name"]
		}
	}
	for _, s := range takes.Steps {
		if strings.HasPrefix(s.Uses, "actions/download-artifact@") && s.With["path"] == "${{ runner.temp }}/linux-agent" {
			down = s.With["pattern"]
		}
	}
	if up != "linux-agent-${{ matrix.arch }}" || down != "linux-agent-*" {
		t.Errorf("交出去的是 %v，取的是 %v", up, down)
	}
	jobs, _, _ := readGate(t, "test.yml")
	for name, c := range map[string]struct {
		job            gateJob
		sums, contexts string
	}{
		"发布的镜像": {takes, "\nLINUX_AGENTS=amd64:${{ needs.agents.outputs.amd64 }} arm64:${{ needs.agents.outputs.arm64 }}\n", "linux-agent=${{ runner.temp }}/linux-agent\n"},
		"真集群的主控": {jobs["cluster-images"], "\n${{ matrix.service == 'controller' && format('LINUX_AGENTS=amd64:{0} arm64:{1}', steps.agents.outputs.amd64, steps.agents.outputs.arm64) || '' }}\n",
			"${{ matrix.service == 'controller' && format('linux-agent={0}/linux-agent', runner.temp) || '' }}"},
	} {
		builds := 0
		for _, s := range c.job.Steps {
			if strings.HasPrefix(s.Uses, "docker/build-push-action@") {
				builds++
				args, _ := s.With["build-args"].(string)
				contexts, _ := s.With["build-contexts"].(string)
				if !strings.Contains(args, c.sums) || !strings.Contains(contexts, c.contexts) {
					t.Errorf("%s：没有把编好的交给构建：%s\n%s", name, args, contexts)
				}
			}
		}
		if builds != 1 {
			t.Errorf("%s 构建了 %d 次", name, builds)
		}
	}
	// 发布调用门禁时两份流水线在同一次运行里，交接的东西不能重名：后交的那个会失败；也不能让一边按开头认时取到另一边的
	names := map[string][]string{}
	for _, file := range []string{"release.yml", "test.yml"} {
		jobs, _, _ := readGate(t, file)
		for _, job := range jobs {
			for _, s := range job.Steps {
				if name, ok := s.With["name"].(string); ok && strings.HasPrefix(s.Uses, "actions/upload-artifact@") {
					fixed, _, _ := strings.Cut(name, "${{")
					names[file] = append(names[file], fixed)
				}
			}
		}
	}
	if len(names["release.yml"]) < 3 || len(names["test.yml"]) < 5 {
		t.Fatalf("只读到这些：%v", names)
	}
	for _, a := range names["release.yml"] {
		if i := slices.IndexFunc(names["test.yml"], func(b string) bool { return strings.HasPrefix(a, b) || strings.HasPrefix(b, a) }); i >= 0 {
			t.Errorf("发布的 %s 与门禁的 %s 认得混", a, names["test.yml"][i])
		}
	}
}

// 交进来的有一样对不上就停；什么都没有交的当场编
func TestPlaceLinux(t *testing.T) {
	const name = "atlhyper-agent-linux-arm64.gz"
	shelf := newMacShelf(t)
	commit := shelf.git("rev-parse", "HEAD")
	program := func(goarch, tags, version, built string) []byte {
		t.Helper()
		out := filepath.Join(t.TempDir(), "program")
		cmd := exec.Command("go", "build", "-buildvcs=true", "-tags", tags, "-ldflags=-s -w -X AtlHyper/common/buildinfo.version="+version+" -X AtlHyper/common/buildinfo.commit="+commit+" -X AtlHyper/common/buildinfo.built="+built, "-o", out, ".")
		cmd.Dir = shelf.repo
		cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+goarch, "CGO_ENABLED=0")
		if said, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, said)
		}
		raw, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		var packed bytes.Buffer
		z := gzip.NewWriter(&packed)
		_, _ = z.Write(raw)
		_ = z.Close()
		return packed.Bytes()
	}
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	right := program("arm64", "remove_all_sd", "dev-1234567", "1767139200")
	shelf.write("main.go", "package main\n\nfunc main() {}\n") // 改了没有提交
	modified := program("arm64", "remove_all_sd", "dev-1234567", "1767139200")
	shelf.git("checkout", "-q", "main.go")

	// 编的那个脚本换成只留个记号的：真的编要很久，由流水线里 controller image for Macs 与 images for real clusters 跑
	scripts := t.TempDir()
	place, err := os.ReadFile("../agentrelease/place-linux.sh")
	if err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{"place-linux.sh": string(place), "build-linux.sh": "#!/bin/sh\necho \"当场编 $*\"\n"} {
		if err := os.WriteFile(filepath.Join(scripts, file), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	both := func(b []byte) string { return "amd64:" + strings.Repeat("0", 64) + " arm64:" + sum(b) }
	for what, c := range map[string]struct {
		given        []byte
		sums, commit string
		ok           bool
		says         string
	}{
		"对得上":          {right, both(right), commit, true, ""},
		"什么都没有交":       {nil, "", commit, true, "当场编 arm64 dev-1234567 " + commit + " 1767139200 "},
		"交了校验和，没有交程序":  {nil, both(right), commit, false, ""},
		"交了程序，没有交校验和":  {right, "", commit, false, ""},
		"这一种架构的校验和是空的": {right, "amd64:" + sum(right) + " arm64:", commit, false, ""},
		"校验和对不上":       {right, both(modified), commit, false, ""},
		"另一个提交的":       {right, both(right), strings.Repeat("a", 40), false, "vcs.revision="},
		"编的时候改动过":      {modified, both(modified), commit, false, "vcs.modified=false"},
		"另一种架构的":       {program("amd64", "remove_all_sd", "dev-1234567", "1767139200"), "", commit, false, "GOARCH=arm64"},
		"编的时候少了标签":     {program("arm64", "other", "dev-1234567", "1767139200"), "", commit, false, "remove_all_sd"},
		"另一版":          {program("arm64", "remove_all_sd", "dev-7654321", "1767139200"), "", commit, false, "version"},
		"另一个时刻的":       {program("arm64", "remove_all_sd", "dev-1234567", "1767139201"), "", commit, false, "built"},
	} {
		t.Run(what, func(t *testing.T) {
			given, dir := t.TempDir(), filepath.Join(t.TempDir(), "placed")
			if c.given != nil {
				if err := os.WriteFile(filepath.Join(given, name), c.given, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if c.sums == "" && c.says != "" && !c.ok {
				c.sums = both(c.given)
			}
			out, err := exec.Command("sh", filepath.Join(scripts, "place-linux.sh"), "arm64", given, c.sums, "dev-1234567", c.commit, "1767139200", dir).CombinedOutput()
			if (err == nil) != c.ok || !strings.Contains(string(out), c.says) {
				t.Errorf("%v\n%s", err, out)
			}
			placed, _ := os.ReadFile(filepath.Join(dir, name))
			if want := c.ok && c.given != nil; bytes.Equal(placed, c.given) != (want || c.given == nil) || !want && placed != nil {
				t.Errorf("放下了 %d 字节", len(placed))
			}
		})
	}
}
