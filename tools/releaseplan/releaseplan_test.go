// Package releaseplan 发布流水线里两个脚本的测试：plan.sh 决定构建什么、打什么标签，tag_release.sh 打正式版本的标签。
package releaseplan

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/util/yaml"
)

func run(t *testing.T, env []string, name string, args ...string) (stdout, stderr string, ok bool) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{name}, args...)...)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + t.TempDir()}, env...)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	return out.String(), errOut.String(), err == nil
}

func chartWith(t *testing.T, appVersion string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Chart.yaml")
	if err := os.WriteFile(path, []byte("apiVersion: v2\nname: atlhyper\nversion: 0.1.0\nappVersion: "+appVersion+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func planEnv(branch string, station, controller bool) []string {
	return []string{"REF=refs/heads/" + branch, fmt.Sprint("STATION=", station), fmt.Sprint("CONTROLLER=", controller)}
}

func TestPlan(t *testing.T) {
	const all = `services=["station","controller"]`
	for name, c := range map[string]struct {
		env        []string
		appVersion string
		want       []string
	}{
		"main 只改了主控也两个都构建":  {planEnv("main", false, true), `"v1.2.3"`, []string{"env_dir=prod", "tag_prefix=v1.2.3", "release_version=v1.2.3", all}},
		"版本号不带引号":           {planEnv("main", true, true), "v1.2.3", []string{"env_dir=prod", "tag_prefix=v1.2.3", "release_version=v1.2.3", all}},
		"dev 只构建改到的，不打正式版本": {planEnv("dev", false, true), `"v1.2.3"`, []string{"env_dir=next", "tag_prefix=dev", "release_version=", `services=["controller"]`}},
		"dev 只改了 Station":   {planEnv("dev", true, false), `"v1.2.3"`, []string{"env_dir=next", "tag_prefix=dev", "release_version=", `services=["station"]`}},
		"dev 什么都没改":         {planEnv("dev", false, false), `"v1.2.3"`, []string{"env_dir=next", "tag_prefix=dev", "release_version=", "services=[]"}},
	} {
		t.Run(name, func(t *testing.T) {
			out, errOut, ok := run(t, c.env, "plan.sh", chartWith(t, c.appVersion))
			if want := strings.Join(c.want, "\n") + "\n"; !ok || out != want {
				t.Errorf("得到\n%s要\n%s%s", out, want, errOut)
			}
		})
	}
	for _, bad := range []string{`""`, "latest", "1.2.3", `"v1.2"`, `"v1.2.3-rc1"`} {
		if out, errOut, ok := run(t, planEnv("main", true, true), "plan.sh", chartWith(t, bad)); ok || !strings.Contains(errOut, "appVersion") {
			t.Errorf("appVersion %s 该被拒：%s%s", bad, out, errOut)
		}
	}
	if _, _, ok := run(t, []string{"REF=refs/heads/main"}, "plan.sh", chartWith(t, `"v1.2.3"`)); ok {
		t.Error("没给改动的结果时该失败，不该当成没改")
	}
}

// 安装包里现在写的版本号过得了检查
func TestPlan_RealChart(t *testing.T) {
	if _, errOut, ok := run(t, planEnv("main", false, false), "plan.sh", "../../deploy/helm/atlhyper/Chart.yaml"); !ok {
		t.Error(errOut)
	}
}

// fakeRegistry 假的镜像仓库：文件 <仓库>/<镜像>:<标签> 的内容是摘要；写着「!503」时回那个状态码。docker 打标签时照抄摘要
type fakeRegistry struct {
	t   *testing.T
	dir string
}

const fakeCurl = `#!/usr/bin/env bash
out="" url="${@: -1}"
while [ $# -gt 0 ]; do [ "$1" = "-o" ] && out="$2"; shift; done
case "$url" in *token*) echo '{"token":"t"}'; exit 0 ;; esac
host=${url#https://}; host=${host%%/*}; [ "$host" = "registry-1.docker.io" ] && host=docker.io
path=${url#*/v2/}; repo=${path%%/manifests/*}; tag=${path##*/}
file="$FAKE_REGISTRY/$host/$repo:$tag"
if [ ! -e "$file" ]; then printf 'HTTP/2 404\r\n' >"$out"; printf 404; exit 0; fi
digest=$(cat "$file")
case "$digest" in !*) printf 'HTTP/2 %s\r\n' "${digest#!}" >"$out"; printf '%s' "${digest#!}"; exit 0 ;; esac
printf 'HTTP/2 200\r\nDocker-Content-Digest: %s\r\n' "$digest" >"$out"; printf 200
`

const fakeDocker = `#!/usr/bin/env bash
[ "$1 $2 $3 $4" = "buildx imagetools create -t" ] || { echo "没料到的 docker $*" >&2; exit 1; }
cp "$FAKE_REGISTRY/$6" "$FAKE_REGISTRY/$5"
`

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	f := &fakeRegistry{t: t, dir: t.TempDir()}
	for name, body := range map[string]string{"curl": fakeCurl, "docker": fakeDocker} {
		if err := os.WriteFile(filepath.Join(f.dir, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

var (
	registries = []string{"docker.io", "ghcr.io"}
	components = []string{"station", "controller"}
)

func imageOf(registry, component string) string {
	return registry + "/example-org/atlhyper-" + component
}

func (f *fakeRegistry) set(image, tag, digest string) {
	f.t.Helper()
	path := filepath.Join(f.dir, image+":"+tag)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(digest), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeRegistry) get(image, tag string) string {
	b, err := os.ReadFile(filepath.Join(f.dir, image+":"+tag))
	if err != nil {
		return ""
	}
	return string(b)
}

func (f *fakeRegistry) release() (out string, ok bool) {
	stdout, stderr, ok := run(f.t, []string{"PATH=" + f.dir + ":" + os.Getenv("PATH"), "FAKE_REGISTRY=" + f.dir,
		"REGISTRIES=" + strings.Join(registries, " "), "IMAGE_NAMESPACE=example-org"}, "tag_release.sh", "v1.2.3", "v1.2.3-abc1234")
	return stdout + stderr, ok
}

// each 每个仓库的每个镜像各一次；n 是第几处
func each(do func(n int, image, component string)) {
	n := 0
	for _, r := range registries {
		for _, c := range components {
			do(n, imageOf(r, c), c)
			n++
		}
	}
}

func TestTagRelease(t *testing.T) {
	for name, c := range map[string]struct {
		released func(n int, component string) string // 正式版本现在指向什么，空 = 没有
		ok       bool
		want     string // 之后都该指向什么：this = 这次的；old = 原样
		says     string
	}{
		"第一次发": {func(int, string) string { return "" }, true, "this", "已打上"},
		"重跑同一次，补上缺的": {func(n int, c string) string {
			if n < 2 {
				return "sha256:new-" + c
			}
			return ""
		}, true, "this", "已打上"},
		"都打过了再跑一次":            {func(_ int, c string) string { return "sha256:new-" + c }, true, "this", "已经是这次的镜像"},
		"没换版本号就合进 main，不改发过的": {func(_ int, c string) string { return "sha256:old-" + c }, true, "old", "以前已经发过"},
		"以前只发了一半": {func(n int, c string) string {
			if n < 2 {
				return "sha256:old-" + c
			}
			return ""
		}, false, "old", "只发了一半"},
		"有的是这次的、有的是以前的": {func(n int, c string) string {
			if n < 2 {
				return "sha256:old-" + c
			}
			return "sha256:new-" + c
		}, false, "old", "只发了一半"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRegistry(t)
			each(func(n int, image, component string) {
				f.set(image, "v1.2.3-abc1234", "sha256:new-"+component)
				if d := c.released(n, component); d != "" {
					f.set(image, "v1.2.3", d)
				}
			})
			out, ok := f.release()
			if ok != c.ok || !strings.Contains(out, c.says) {
				t.Errorf("成功 %v（要 %v），要说「%s」：%s", ok, c.ok, c.says, out)
			}
			each(func(n int, image, component string) {
				want := "sha256:new-" + component
				if c.want == "old" {
					want = c.released(n, component)
				}
				if got := f.get(image, "v1.2.3"); got != want {
					t.Errorf("%s:v1.2.3 是 %q，要 %q", image, got, want)
				}
			})
		})
	}
}

// 查不到（限流、仓库出错）和「没有这个标签」是两回事：查不到时一个都不打
func TestTagRelease_LookupFailureIsNotMissing(t *testing.T) {
	for name, broken := range map[string]string{"正式版本查不到": "v1.2.3", "这次的标签查不到": "v1.2.3-abc1234"} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRegistry(t)
			each(func(_ int, image, component string) { f.set(image, "v1.2.3-abc1234", "sha256:new-"+component) })
			f.set(imageOf("ghcr.io", "controller"), broken, "!429")
			if out, ok := f.release(); ok || !strings.Contains(out, "429") {
				t.Errorf("该失败并写明 429：%s", out)
			}
			if got := f.get(imageOf("docker.io", "station"), "v1.2.3"); got != "" {
				t.Errorf("不该打上任何一个：%s", got)
			}
		})
	}
	t.Run("有一个镜像没推成", func(t *testing.T) {
		f := newFakeRegistry(t)
		each(func(n int, image, component string) {
			if n > 0 {
				f.set(image, "v1.2.3-abc1234", "sha256:new-"+component)
			}
		})
		if out, ok := f.release(); ok || !strings.Contains(out, "不存在") {
			t.Errorf("该失败：%s", out)
		}
	})
}

type workflowJob struct {
	Needs       any               `json:"needs"`
	If          string            `json:"if"`
	Permissions map[string]string `json:"permissions"`
	Steps       []struct {
		ID  string            `json:"id"`
		Run string            `json:"run"`
		Env map[string]string `json:"env"`
	} `json:"steps"`
}

// 流水线真的在用这两个脚本；正式版本等两个镜像都推完、只在有版本号时打
func TestWorkflowUsesScripts(t *testing.T) {
	raw, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]workflowJob `json:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &workflow); err != nil {
		t.Fatal(err)
	}
	ran := func(job, script string) bool {
		for _, step := range workflow.Jobs[job].Steps {
			if strings.Contains(step.Run, script) {
				return true
			}
		}
		return false
	}
	if !ran("plan", "tools/releaseplan/plan.sh deploy/helm/atlhyper/Chart.yaml") {
		t.Error("plan 没有用 plan.sh")
	}
	release := workflow.Jobs["release-tag"]
	if !ran("release-tag", "tools/releaseplan/tag_release.sh") {
		t.Error("release-tag 没有用 tag_release.sh")
	}
	if needs := fmt.Sprint(release.Needs); needs != "[plan publish]" {
		t.Errorf("release-tag 要等 %s，应等 plan 与 publish", needs)
	}
	if release.If != "needs.plan.outputs.release_version != ''" {
		t.Errorf("release-tag 的条件：%s", release.If)
	}
	for name, job := range workflow.Jobs {
		for _, step := range job.Steps {
			if strings.Contains(step.Run, "| tee") && !strings.Contains(step.Run, "set -o pipefail") {
				t.Errorf("%s 里有一步接着 tee 却没开 pipefail：前面失败会被当成成功", name)
			}
		}
	}
	if release.Permissions["packages"] != "write" {
		t.Error("release-tag 没有推 GHCR 的权限")
	}
}

// 出正式镜像之前跑全套：main 要 full，full 时竞态检测与浏览器测试真的在跑；不给 full 的调用方也按全套
func TestWorkflowMainRunsEverything(t *testing.T) {
	read := func(name string) string {
		raw, err := os.ReadFile("../../.github/workflows/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	var release struct {
		Jobs map[string]struct {
			Uses string         `json:"uses"`
			With map[string]any `json:"with"`
		} `json:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(read("release.yml")), &release); err != nil {
		t.Fatal(err)
	}
	if test := release.Jobs["test"]; test.Uses != "./.github/workflows/test.yml" || test.With["full"] != "${{ github.ref == 'refs/heads/main' }}" {
		t.Errorf("release.yml 的 test 没有在 main 上要全套：%+v", test)
	}
	raw := read("test.yml")
	var gate struct {
		Env  map[string]string `json:"env"`
		Jobs map[string]struct {
			If       string `json:"if"`
			Strategy struct {
				Matrix map[string]any `json:"matrix"`
			} `json:"strategy"`
			Steps []struct {
				Run string `json:"run"`
			} `json:"steps"`
		} `json:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(raw), &gate); err != nil {
		t.Fatal(err)
	}
	const full = "github.event_name == 'pull_request' || inputs.full == true"
	if gate.Env["FULL"] != "${{ "+full+" }}" || strings.Count(raw, "default: true") != 2 {
		t.Errorf("test.yml 的 FULL 变了：%q", gate.Env["FULL"])
	}
	for job, run := range map[string]string{"race": "go test -race", "browser": "npx playwright test"} {
		if gate.Jobs[job].If != "${{ !inputs.seeds && ("+full+") }}" {
			t.Errorf("%s 不是全套就跑：%q", job, gate.Jobs[job].If)
		}
		if !slices.ContainsFunc(gate.Jobs[job].Steps, func(s struct {
			Run string `json:"run"`
		}) bool {
			return strings.HasPrefix(s.Run, run)
		}) {
			t.Errorf("全套里没有跑「%s」", run)
		}
	}
	// 出镜像之前（dev 只跑快的也一样）：刚导出的页面编得进主控；浏览器测试打开的是带着页面的主控
	for job, run := range map[string]string{"web": "go test -count=1 -tags webui ./atlhyper_master_v2/webui", "browser": "npm run build:e2e"} {
		if !slices.ContainsFunc(gate.Jobs[job].Steps, func(s struct {
			Run string `json:"run"`
		}) bool {
			return s.Run == run
		}) {
			t.Errorf("%s 里没有跑「%s」", job, run)
		}
	}
	if got := fmt.Sprint(gate.Jobs["race"].Strategy.Matrix["group"]); got != fmt.Sprint(raceGroups) {
		t.Errorf("race 分的几份是 %s，应为 %v", got, raceGroups)
	}
	if shards := gate.Jobs["browser"].Strategy.Matrix["shard"].([]any); !strings.Contains(raw, fmt.Sprintf("--shard=${{ matrix.shard }}/%d", len(shards))) {
		t.Errorf("浏览器测试分了 %d 份，与 --shard 写的总数对不上", len(shards))
	}
}

// raceGroups 带竞态检测的测试分的几份（race_packages.sh 的参数）
var raceGroups = []string{"master", "storage", "aiops", "rest"}

// 各份合起来正好是全部的包，没有重复的
func TestRacePackages_CoverEverythingOnce(t *testing.T) {
	list := func(name string, args ...string) []string {
		cmd := exec.Command(name, args...)
		cmd.Dir = "../.."
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s %v: %v", name, args, err)
		}
		return strings.Fields(string(out))
	}
	var got []string
	for _, group := range raceGroups {
		packages := list("bash", "tools/releaseplan/race_packages.sh", group)
		if len(packages) == 0 {
			t.Errorf("%s 里一个包都没有", group)
		}
		got = append(got, packages...)
	}
	want := list("go", "list", "./...")
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("各份合起来 %d 个包，全部是 %d 个", len(got), len(want))
	}
}
