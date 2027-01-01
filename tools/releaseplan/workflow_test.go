package releaseplan

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/util/yaml"
)

const workflowPath = "../../.github/workflows/release.yml"

type workflowStep struct {
	Name string            `json:"name"`
	Uses string            `json:"uses"`
	Env  map[string]string `json:"env"`
	With map[string]any    `json:"with"`
	Run  string            `json:"run"`
}

type workflow struct {
	Env  map[string]string `json:"env"`
	Jobs map[string]struct {
		Steps []workflowStep `json:"steps"`
	} `json:"jobs"`
}

func readWorkflow(t *testing.T) (workflow, string) {
	t.Helper()
	b, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatal(err)
	}
	var w workflow
	if err := yaml.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	return w, string(b)
}

func (w workflow) step(t *testing.T, job, name string) workflowStep {
	t.Helper()
	i := slices.IndexFunc(w.Jobs[job].Steps, func(s workflowStep) bool { return s.Name == name })
	if i < 0 {
		t.Fatalf("%s 里没有「%s」这一步", job, name)
	}
	return w.Jobs[job].Steps[i]
}

var expression = regexp.MustCompile(`\$\{\{\s*([^}]*?)\s*\}\}`)

// expand 把 ${{ … }} 换成给定的值；没给的当场失败（流水线里多用了一个值，测试要跟着说清它是什么）
func expand(t *testing.T, s string, values map[string]string) string {
	t.Helper()
	return expression.ReplaceAllStringFunc(s, func(m string) string {
		key := expression.FindStringSubmatch(m)[1]
		v, ok := values[key]
		if !ok {
			t.Fatalf("流水线用到了没给的值：%s", key)
		}
		return v
	})
}

// recorder 假的命令：把收到的参数逐行记下来
const recorder = `#!/usr/bin/env bash
printf '%s' "$(basename "$0")" >>"$CALLS"; printf ' %s' "$@" >>"$CALLS"; echo >>"$CALLS"
case "$(basename "$0") $*" in
  "git clone"*) mkdir -p "$FAKE_CONFIG/clusters/requiem/apps/atlhyper/"{next,prod} ;;
  "git diff --cached --quiet") exit 1 ;;
  "docker buildx imagetools inspect --raw"*) echo '{"manifests":[{"platform":{"architecture":"arm64"}},{"platform":{"architecture":"amd64"}}]}' ;;
esac
`

const (
	fakeSHA = "0123456789abcdef0123456789abcdef01234567"
	fakeTag = "0123456"
)

// playStep 用假的 docker / git / kustomize 跑流水线里的一步，返回各命令收到的参数与临时目录（代替 /tmp）
func playStep(t *testing.T, branch, job, name string) (calls []string, dir string) {
	t.Helper()
	w, _ := readWorkflow(t)
	step := w.step(t, job, name)
	envDir, prefix := "next", "dev"
	if branch == "main" {
		envDir, prefix = "prod", "v1.2.3"
	}
	dir = t.TempDir()
	values := map[string]string{
		"matrix.service": "controller", "github.repository": "example-org/atlhyper", "github.server_url": "https://github.example", "github.sha": fakeSHA,
		"needs.plan.outputs.tag_prefix": prefix, "needs.plan.outputs.env_dir": envDir, "steps.sha.outputs.sha7": fakeTag,
		"steps.config-token.outputs.token": "t",
	}
	env := []string{"CALLS=" + filepath.Join(dir, "calls"), "FAKE_CONFIG=" + filepath.Join(dir, "config"), "GITHUB_REF=refs/heads/" + branch, "GITHUB_SHA=" + fakeSHA}
	for k, v := range w.Env {
		values["env."+k] = v
		env = append(env, k+"="+v)
	}
	for k, v := range step.Env {
		env = append(env, k+"="+expand(t, v, values))
	}
	bin := filepath.Join(dir, "bin")
	for _, d := range []string{bin, filepath.Join(dir, "digests")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []string{"docker", "git", "kustomize"} {
		if err := os.WriteFile(filepath.Join(bin, c), []byte(recorder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "digests", "aaaa"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "step.sh")
	body := "set -e\n" + strings.ReplaceAll(expand(t, step.Run, values), "/tmp/", dir+"/")
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, ok := run(t, append(env, "PATH="+bin+":"+os.Getenv("PATH")), script)
	if !ok {
		t.Fatalf("这一步失败了：%s%s", out, errOut)
	}
	b, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.ReplaceAll(strings.TrimSpace(string(b)), dir, "<tmp>"), "\n"), dir
}

// 回写进 config 仓的内容：Pod 从 GHCR 拉，等号左边（kustomize 按它匹配清单）不带仓库
func TestWorkflow_ConfigWriteBack(t *testing.T) {
	for branch, want := range map[string]struct{ dir, tag string }{"dev": {"next", "dev-0123456"}, "main": {"prod", "v1.2.3-0123456"}} {
		t.Run(branch, func(t *testing.T) {
			calls, dir := playStep(t, branch, "publish", "Update config repo")
			for _, c := range []string{
				"kustomize edit set image bukahou/atlhyper-controller=ghcr.io/bukahou/atlhyper-controller:" + want.tag,
				"git add -- clusters/requiem/apps/atlhyper/" + want.dir,
				"git commit -m deploy(atlhyper/" + want.dir + "/controller): " + want.tag,
				"git push",
			} {
				if !slices.Contains(calls, c) {
					t.Errorf("缺 %q：\n%s", c, strings.Join(calls, "\n"))
				}
			}
			source, err := os.ReadFile(filepath.Join(dir, "config/clusters/requiem/apps/atlhyper", want.dir, "source-controller.json"))
			if wanted := `{"repo":"example-org/atlhyper","sha":"` + fakeSHA + `","branch":"` + branch + `"}` + "\n"; err != nil || string(source) != wanted {
				t.Errorf("记下的源码提交 = %q %v", source, err)
			}
		})
	}
}

// 合并清单只在 GHCR 上做：dev 只打不可变的标签，main 另打 latest
func TestWorkflow_ManifestList(t *testing.T) {
	const image = "ghcr.io/bukahou/atlhyper-controller"
	for branch, tags := range map[string]string{"dev": "-t " + image + ":dev-0123456", "main": "-t " + image + ":v1.2.3-0123456 -t " + image + ":latest"} {
		t.Run(branch, func(t *testing.T) {
			calls, _ := playStep(t, branch, "publish", "Create manifest list & push")
			create := slices.DeleteFunc(calls, func(c string) bool { return !strings.Contains(c, "imagetools create") })
			want := "docker buildx imagetools create " + tags + " --annotation index:org.opencontainers.image.source=https://github.example/example-org/atlhyper " + image + "@sha256:aaaa"
			if !slices.Equal(create, []string{want}) {
				t.Errorf("得到\n%s\n要\n%s", strings.Join(create, "\n"), want)
			}
		})
	}
}

// 只登录、只推、只打标签到 GHCR；不再要 Docker Hub 的密钥与选仓库的变量
func TestWorkflow_OnlyGHCR(t *testing.T) {
	w, text := readWorkflow(t)
	for _, gone := range []string{"docker.io", "DOCKER_USERNAME", "DOCKER_PASSWORD", "DEPLOY_REGISTRY", "DockerHub", "Docker Hub"} {
		if strings.Contains(text, gone) {
			t.Errorf("还写着 %s", gone)
		}
	}
	values := map[string]string{"matrix.service": "controller", "github.actor": "a", "secrets.GITHUB_TOKEN": "t"}
	for k, v := range w.Env {
		values["env."+k] = v
	}
	logins := 0
	for job, j := range w.Jobs {
		for _, s := range j.Steps {
			if !strings.HasPrefix(s.Uses, "docker/login-action@") {
				continue
			}
			logins++
			if registry, _ := s.With["registry"].(string); expand(t, registry, values) != "ghcr.io" {
				t.Errorf("%s 登录的是 %q", job, registry)
			}
		}
	}
	if logins != 3 { // 构建、合并清单、打正式版本的标签
		t.Errorf("登录 GHCR 的有 %d 处，应为 3 处", logins)
	}
	outputs, _ := w.step(t, "build", "Build & push by digest").With["outputs"].(string)
	if want := "type=image,name=ghcr.io/bukahou/atlhyper-controller,push-by-digest=true,name-canonical=true,push=true"; expand(t, outputs, values) != want {
		t.Errorf("构建推到 %s", expand(t, outputs, values))
	}
	if got := expand(t, w.step(t, "release-tag", "Tag release version").Env["REGISTRIES"], values); got != "ghcr.io" {
		t.Errorf("正式版本的标签打在 %q", got)
	}
}

// 流水线分的组件与 plan.sh 收的一致，每个都有自己的 Dockerfile；装进镜像的代码改了就要重新构建
func TestWorkflow_ComponentFilters(t *testing.T) {
	w, _ := readWorkflow(t)
	var filters map[string][]any
	raw, _ := w.step(t, "plan", "Path filter").With["filters"].(string)
	if err := yaml.Unmarshal([]byte(raw), &filters); err != nil {
		t.Fatal(err)
	}
	delete(filters, "shared") // 只是给别的几条引用的
	if len(filters) != len(components) {
		t.Errorf("过滤器有 %d 个组件，应为 %v", len(filters), components)
	}
	pack := w.step(t, "plan", "Decide components & tags")
	for _, c := range components {
		if want := "${{ steps.filter.outputs." + c + " }}"; pack.Env[strings.ToUpper(c)] != want {
			t.Errorf("%s 改没改没有传给 plan.sh：%q", c, pack.Env[strings.ToUpper(c)])
		}
		if _, err := os.Stat("../../deploy/docker/Dockerfile." + c); err != nil {
			t.Error(err)
		}
	}
	for component, paths := range map[string][]string{
		"station":    {"atlhyper_station/**", "atlhyper_agent_v2/**", "cmd/atlhyper_station/**", "atlhyper_agent/**", "cmd/atlhyper_agent/**"},
		"controller": {"atlhyper_master_v2/**", "cmd/atlhyper_master_v2/**", "atlhyper_web/**", "atlhyper_agent/**", "cmd/atlhyper_agent/**"}, // 页面编在主控里，外面的机器用的程序也装在它的镜像里
	} {
		for _, path := range paths {
			if !slices.Contains(filters[component], any(path)) {
				t.Errorf("改了 %s 没有重新构建 %s", path, component)
			}
		}
	}
	for component, entries := range filters {
		for _, path := range flatPaths(entries) {
			if _, err := os.Stat(filepath.Join("../..", strings.TrimSuffix(path, "/**"))); err != nil {
				t.Errorf("%s 的名单里写着 %s，仓里没有：改到真的那一处时不会重新构建。改成现在的位置，或删掉这一行", component, path)
			}
		}
	}
	for _, path := range []string{"atlhyper_station/**", "atlhyper_agent_v2/**"} {
		if slices.Contains(filters["controller"], any(path)) {
			t.Errorf("主控的镜像里没有站点的代码，改了 %s 不用重新构建它", path)
		}
	}
	if slices.Contains(filters["station"], any("atlhyper_web/**")) {
		t.Error("只改页面不用重新构建 Station")
	}
}

// flatPaths 一个组件的名单：引用别的名单的那一条（YAML 里的 *shared）摊开
func flatPaths(entries []any) (paths []string) {
	for _, entry := range entries {
		switch v := entry.(type) {
		case string:
			paths = append(paths, v)
		case []any:
			paths = append(paths, flatPaths(v)...)
		}
	}
	return paths
}

// 镜像里的程序用到仓里的哪个文件夹，那个组件的名单就要管到它；名单里写着的代码文件夹也都真的用到
func TestWorkflow_ComponentFiltersMatchImports(t *testing.T) {
	w, _ := readWorkflow(t)
	var filters map[string][]any
	raw, _ := w.step(t, "plan", "Path filter").With["filters"].(string)
	if err := yaml.Unmarshal([]byte(raw), &filters); err != nil {
		t.Fatal(err)
	}
	for component, programs := range map[string][]string{
		"station":    {"./cmd/atlhyper_station", "./cmd/atlhyper_agent"},
		"controller": {"./cmd/atlhyper_master_v2", "./cmd/atlhyper_agent"},
	} {
		list := exec.Command("go", append([]string{"list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}"}, programs...)...)
		list.Dir = "../.."
		out, err := list.Output()
		if err != nil {
			t.Fatalf("go list %v：%v", programs, err)
		}
		paths := flatPaths(filters[component])
		used := map[string]bool{}
		for pkg := range strings.Lines(string(out)) {
			dir, ours := strings.CutPrefix(strings.TrimSpace(pkg), "AtlHyper/")
			if !ours {
				continue
			}
			i := slices.IndexFunc(paths, func(path string) bool { return strings.HasPrefix(dir+"/", strings.TrimSuffix(path, "**")) })
			if i < 0 {
				t.Errorf("%s 的镜像里有 %s，名单没有管到它：改了不会重新构建", component, dir)
				continue
			}
			used[paths[i]] = true
		}
		if len(used) < 4 {
			t.Fatalf("%s 只对上 %d 条，查的地方不对", component, len(used))
		}
		for _, path := range paths {
			if program := strings.HasPrefix(path, "atlhyper_") || strings.HasPrefix(path, "cmd/"); program && path != "atlhyper_web/**" && !used[path] {
				t.Errorf("%s 的名单里有 %s，镜像里没有它的代码：改了它也会白白重新构建", component, path)
			}
		}
	}
}

// 主控的镜像一定带着页面：网页先构建、放进主控编译的目录，编译时加 webui 标记（没有页面就编译失败）；
// 两边的版本是同一个，不然开着的网页会以为一直有新版
func TestControllerImage_CarriesPages(t *testing.T) {
	b, err := os.ReadFile("../../deploy/docker/Dockerfile.controller")
	if err != nil {
		t.Fatal(err)
	}
	web, rest, ok := strings.Cut(string(b), "AS builder")
	builder, _, ok2 := strings.Cut(rest, "\nFROM ")
	if !ok || !ok2 || !strings.Contains(web, "FROM --platform=$BUILDPLATFORM node:") {
		t.Fatal("先构建网页、再编主控：两段认不出来")
	}
	for _, want := range []string{"RUN npm run build", "ARG VERSION=local\nENV NEXT_PUBLIC_APP_VERSION=$VERSION"} {
		if !strings.Contains(web, want) {
			t.Errorf("网页那一段缺 %q", want)
		}
	}
	for _, want := range []string{"COPY --from=web /app/atlhyper_master_v2/webui/dist ./atlhyper_master_v2/webui/dist", "go build -tags webui ", "buildinfo.version=${VERSION}"} {
		if !strings.Contains(builder, want) {
			t.Errorf("主控那一段缺 %q", want)
		}
	}
	if strings.Index(builder, "COPY . .") > strings.Index(builder, "COPY --from=web") {
		t.Error("网页要在 COPY . . 之后放进去，不然会被盖掉")
	}
	if early := strings.Index(builder, " go build -o /dev/null "); early < 0 || early > strings.Index(builder, "COPY --from=web") {
		t.Error("没有网页的那一遍要在放进网页之前编，才能与导出网页同时进行")
	}
}

// 编译的中间产物不进镜像层：进了的话，流水线每次构建都要往缓存里存几百 MB 再也用不到的东西
func TestImages_CompileCacheStaysOut(t *testing.T) {
	for _, c := range components {
		b, err := os.ReadFile("../../deploy/docker/Dockerfile." + c)
		if err != nil {
			t.Fatal(err)
		}
		builds := 0
		for line := range strings.Lines(string(b)) {
			if strings.HasPrefix(line, "#") || !strings.Contains(line, "go build ") {
				continue
			}
			builds++ // 当场编 Agent 的那几步另在 TestImages_PlaceTheLinuxAgent 里核对
			if !strings.HasPrefix(line, "RUN --mount=type=cache,target=/root/.cache/go-build go build ") {
				t.Errorf("%s 编译时没把中间产物放在外面：%s", c, line)
			}
		}
		if builds == 0 {
			t.Errorf("%s 里没找到编译那一步", c)
		}
	}
}
