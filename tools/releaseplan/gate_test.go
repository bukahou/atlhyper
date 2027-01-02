package releaseplan

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/util/yaml"
)

// gateJob 流水线里的一个 job，只读这里要核对的几样
type gateJob struct {
	If     string `json:"if"`
	RunsOn string `json:"runs-on"`
	Uses   string `json:"uses"`
	Needs  any    `json:"needs"`
	// Outputs 交给后面的任务的
	Outputs map[string]string `json:"outputs"`
	With    map[string]any    `json:"with"`
	// Permissions 没有写时跟着调用方的
	Permissions map[string]string `json:"permissions"`
	Strategy    struct {
		Matrix map[string]any `json:"matrix"`
	} `json:"strategy"`
	Steps []struct {
		Uses string         `json:"uses"`
		If   string         `json:"if"`
		Run  string         `json:"run"`
		With map[string]any `json:"with"`
	} `json:"steps"`
}

// eachArch 两种架构各用自己的机器，⛔ 不靠模拟
const eachArch = "${{ matrix.arch == 'arm64' && 'ubuntu-24.04-arm' || 'ubuntu-latest' }}"

func (j gateJob) runs(prefix string) bool {
	for _, s := range j.Steps {
		for line := range strings.Lines(s.Run) {
			if strings.HasPrefix(strings.TrimSpace(line), prefix) {
				return true
			}
		}
	}
	return false
}

func readGate(t *testing.T, file string) (jobs map[string]gateJob, triggers map[string]any, raw string) {
	t.Helper()
	b, err := os.ReadFile("../../.github/workflows/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		On   map[string]any     `json:"true"` // YAML 1.1 把没加引号的 on 当成布尔值
		Jobs map[string]gateJob `json:"jobs"`
	}
	if err := yaml.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	return w.Jobs, w.On, string(b)
}

// 推开发分支什么都不跑；推 dev 只跑轻的（真的环境里跑的不在内）；推 main、PR 到 main 全部都跑
func TestGate_WhatRunsWhen(t *testing.T) {
	const (
		always = "${{ !inputs.seeds && !inputs.real }}"
		full   = "${{ !inputs.seeds && !inputs.real && (github.event_name == 'pull_request' || inputs.full == true) }}"
		light  = "${{ !inputs.seeds && !inputs.real && github.event_name != 'pull_request' && inputs.full != true }}"
		// 真的环境里跑的：全部都跑时跑，也能单独选
		store    = "${{ !inputs.seeds && (inputs.real == 'clickhouse' || (!inputs.real && (github.event_name == 'pull_request' || inputs.full == true))) }}"
		mysql    = "${{ !inputs.seeds && (inputs.real == 'mysql' || inputs.real == 'tidb' || (!inputs.real && (github.event_name == 'pull_request' || inputs.full == true))) }}"
		mac      = "${{ !inputs.seeds && (inputs.real == 'mac' || (!inputs.real && (github.event_name == 'pull_request' || inputs.full == true))) }}"
		install  = "${{ !inputs.seeds && (inputs.real == 'mac' || inputs.real == 'mac-install' || (!inputs.real && (github.event_name == 'pull_request' || inputs.full == true))) }}"
		clusters = "${{ !inputs.seeds && inputs.real != 'clickhouse' && inputs.real != 'mysql' && inputs.real != 'tidb' && inputs.real != 'mac' && inputs.real != 'mac-install' && (inputs.real || github.event_name == 'pull_request' || inputs.full == true) }}"
	)
	release, _, _ := readGate(t, "release.yml")
	if test := release["test"]; test.Uses != "./.github/workflows/test.yml" || test.With["full"] != "${{ github.ref == 'refs/heads/main' }}" {
		t.Errorf("release.yml 调用门禁的写法变了：%+v", test)
	}
	jobs, triggers, raw := readGate(t, "test.yml")
	if _, ok := triggers["push"]; ok || len(triggers) != 3 || strings.Count(raw, "default: true") != 2 {
		t.Errorf("门禁的触发变了：%v", triggers)
	}
	if want := "FULL: ${{ github.event_name == 'pull_request' || inputs.full == true }}\n"; !strings.Contains(raw, want) {
		t.Errorf("test.yml 里没有 %q", want)
	}
	if strings.Contains(raw, "(inputs.real, '") { // 按开头认会认错：machine 也是 mac 开头
		t.Error("单选哪一种要整个比")
	}
	want := map[string]struct {
		when string
		runs []string
	}{
		"go":             {always, []string{"go build ./...", "go vet ./...", "go vet -tags realstore,realcluster,realmac ./atlhyper_station/repository/ch/storetest ./tools/realcluster ./tools/realmac", "go run ./tools/apireconcile -check"}},
		"web":            {always, []string{"npm run api:gen", "npm run lint", "npm test"}},
		"pages":          {always, []string{"npm run build", "go test -count=1 -tags webui ./atlhyper_master/api/webui"}},
		"light":          {light, []string{"go test -short -count=1 "}},
		"race":           {full, []string{"go test -race -short -count=1 "}},
		"heavy":          {full, []string{"go run ./tools/checkplan heavy "}},
		"browser":        {full, []string{"npx playwright test "}},
		"store":          {store, []string{"go test -tags realstore -count=1 "}},
		"mysql":          {mysql, []string{"tools/realmysql/up.sh docker.io/library/mysql:8.4.", "tools/realmysql/up-tidb.sh docker.io/pingcap/tidb:v8.5.", "go test -count=1 "}},
		"cluster-images": {clusters, []string{`tools/agentrelease/build-linux.sh "$arch" ci `, "tools/realcluster/newer-agents.sh "}},
		"clusters":       {clusters, []string{"tools/realcluster/up.sh ${{ matrix.entry }} ", "go test -tags realcluster -count=1 "}},
		"mac":            {mac, []string{"go build -o ", "go vet ./atlhyper_agent/... ./cmd/atlhyper_agent", "go test -count=1 -v -run '^TestMac_' ./atlhyper_agent/nodemetrics/... ./atlhyper_agent/namedfiles ./atlhyper_agent/outside", "go test -count=1 -timeout 20m -skip '^TestMac_' ./atlhyper_agent/embedded/... "}},
		"mac-install":    {install, []string{"tools/agentrelease/build-mac.sh ", "tools/realmac/build.sh ", "go test -tags realmac -count=1 "}},
		"mac-image":      {"${{ !inputs.seeds && !inputs.steps && github.event_name != 'pull_request' && (inputs.real == 'mac' || (!inputs.real && inputs.full == true)) }}", []string{"tools/agentrelease/pick-mac.sh ", "tools/realmac/check-image.sh "}},
		"mac-machines":   {strings.Replace(install, "${{ ", "${{ always() && ", 1), []string{`tools/releaseplan/mac_queue.sh "agent on macOS" "install on macOS"`}},
		"seeds":          {"${{ inputs.seeds }}", []string{"go test ./atlhyper_master/scenarios "}},
	}
	if len(jobs) != len(want) {
		t.Errorf("门禁有 %d 个 job，这里核对了 %d 个", len(jobs), len(want))
	}
	for name, w := range want {
		if on := jobs[name].RunsOn; on != "ubuntu-latest" && (name != "mac" && name != "mac-install" || on != "macos-26") { // 名字带 -large、-xlarge 的要收费
			t.Errorf("%s 用的是 %q 这种机器", name, on)
		}
		if jobs[name].If != w.when {
			t.Errorf("%s 什么时候跑变了：%q", name, jobs[name].If)
		}
		for _, r := range w.runs {
			if !jobs[name].runs(r) {
				t.Errorf("%s 里没有跑「%s」", name, r)
			}
		}
	}
}

// 被调用的门禁里，哪个任务要的权限都不比调用它的给的多：多了 GitHub 不让整条发布流水线起来，而且只有推上去才看得到
func TestGate_AsksForNoMoreThanItsCaller(t *testing.T) {
	release, _, _ := readGate(t, "release.yml")
	given := release["test"].Permissions
	if len(given) == 0 {
		t.Fatal("调用门禁的那个任务没有写权限：给的是仓库默认的，说不准")
	}
	jobs, _, _ := readGate(t, "test.yml")
	asked := 0
	for name, job := range jobs {
		for scope, level := range job.Permissions {
			asked++
			if given[scope] != level && given[scope] != "write" {
				t.Errorf("%s 要 %s: %s，调用方给的是 %q", name, scope, level, given[scope])
			}
		}
	}
	if asked == 0 {
		t.Error("一个写了权限的任务都没有，等于没有核对")
	}
}

// 打镜像不等测试，发布等两边：测试没过时镜像没有标签、config 仓不动
func TestGate_PublishWaitsForTests(t *testing.T) {
	jobs, _, _ := readGate(t, "release.yml")
	if got := fmt.Sprint(jobs["build"].Needs); got != "[plan agents]" {
		t.Errorf("构建在等 %s", got)
	}
	if got := fmt.Sprint(jobs["publish"].Needs); got != "[plan test build]" || jobs["publish"].If != "" {
		t.Errorf("发布在等 %s，另有条件 %q；有一个没过就不许发布", got, jobs["publish"].If)
	}
	for name, j := range jobs {
		for _, s := range j.Steps {
			if name != "publish" && name != "release-tag" && (strings.Contains(s.Run, "imagetools create") || strings.Contains(s.Run, "git push")) {
				t.Errorf("%s 也在打标签或写 config 仓，它不等测试", name)
			}
		}
	}
}

// 页面只构建一次，几份浏览器测试用同一个带页面的主控
func TestGate_PagesBuiltOnce(t *testing.T) {
	jobs, _, raw := readGate(t, "test.yml")
	if n := strings.Count(raw, "npm run build\n"); n != 1 {
		t.Errorf("门禁里构建了 %d 次页面", n)
	}
	if jobs["browser"].Needs != "pages" || !jobs["pages"].runs("KIT_PAGE=on node scripts/pack-pages.mjs && npm run build:e2e:master") {
		t.Error("浏览器测试用的主控不是 pages 那个 job 编的")
	}
	var up, down any
	for _, s := range jobs["pages"].Steps {
		if strings.HasPrefix(s.Uses, "actions/upload-artifact@") {
			up = s.With["name"]
		}
	}
	for _, s := range jobs["browser"].Steps {
		if strings.HasPrefix(s.Uses, "actions/download-artifact@") {
			down = s.With["name"]
		}
	}
	if up == nil || up != down {
		t.Errorf("交出去的是 %v，取的是 %v", up, down)
	}
}

// 分成几份跑的：份数与命令里写的总数对得上
func TestGate_Shards(t *testing.T) {
	jobs, _, _ := readGate(t, "test.yml")
	for job, command := range map[string]string{"browser": "npx playwright test --shard=${{ matrix.shard }}/%d", "heavy": "go run ./tools/checkplan heavy -shard ${{ matrix.shard }}/%d"} {
		shards, _ := jobs[job].Strategy.Matrix["shard"].([]any)
		if want := fmt.Sprintf(command, len(shards)); len(shards) == 0 || !jobs[job].runs(want) {
			t.Errorf("%s 分了 %d 份，没有跑「%s」", job, len(shards), want)
		}
	}
}

// goTestParts 按包分份的 job 每一份的包与挑测试的参数
func goTestParts(t *testing.T, job gateJob) (groups []string, picks map[string][]string) {
	t.Helper()
	picks = map[string][]string{}
	parts, _ := job.Strategy.Matrix["include"].([]any)
	for _, p := range parts {
		part := p.(map[string]any)
		g, _ := part["groups"].(string)
		if pick, ok := part["pick"].(string); ok {
			picks[g] = append(picks[g], pick)
			if len(picks[g]) > 1 {
				continue // 同一组按测试名分成两份：包只数一次，两份合起来正好是全部在下面核对
			}
		}
		groups = append(groups, strings.Fields(g)...)
	}
	return groups, picks
}

// 轻的、带竞态检测的各份合起来都正好是全部的包；一个包按测试名分成两份的，一份挑、一份排除，用的是同一个式子
func TestGate_GoTestPartsCoverEverythingOnce(t *testing.T) {
	jobs, _, _ := readGate(t, "test.yml")
	list := func(name string, args ...string) []string {
		cmd := exec.Command(name, args...)
		cmd.Dir = "../.."
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s %v: %v", name, args, err)
		}
		return slices.Sorted(strings.FieldsSeq(string(out)))
	}
	want := list("go", "list", "./...")
	for _, job := range []string{"light", "race"} {
		groups, picks := goTestParts(t, jobs[job])
		if got := list("bash", append([]string{"tools/releaseplan/race_packages.sh"}, groups...)...); !slices.Equal(got, want) {
			t.Errorf("%s 各份合起来 %d 个包，全部是 %d 个", job, len(got), len(want))
		}
		for group, pair := range picks {
			slices.Sort(pair)
			run, ok := strings.CutPrefix(pair[0], "-run ")
			if len(pair) != 2 || !ok || pair[1] != "-skip "+run {
				t.Errorf("%s 的 %s 分成的几份合起来不是正好全部：%v", job, group, pair)
			}
		}
	}
	for _, bad := range [][]string{{}, {"nothing"}} {
		if out, _, ok := run(t, nil, "race_packages.sh", bad...); ok {
			t.Errorf("%v 该失败，得到 %s", bad, out)
		}
	}
}

// Go 的缓存同一个键只存得进一次，先跑完的先存：大家用的那个键只许编得最全的任务存，别的只取；要另存的写明 cache-dependency-path，键不一样
func TestGate_OnlyOneJobSavesTheGoCache(t *testing.T) {
	jobs, _, _ := readGate(t, "test.yml")
	var saves []string
	own := map[any]string{}
	takes := 0
	for name, job := range jobs {
		for _, s := range job.Steps {
			switch {
			case strings.HasPrefix(s.Uses, "actions/setup-go@") && s.With["cache"] != false: // 不写就是存
				key := s.With["cache-dependency-path"]
				if key == nil {
					saves = append(saves, name)
				} else if own[key] != "" {
					t.Errorf("%s 与 %s 存的是同一个键", name, own[key])
				} else {
					own[key] = name
				}
			case strings.HasPrefix(s.Uses, "actions/cache@"), strings.HasPrefix(s.Uses, "actions/cache/save@"):
				t.Errorf("%s 另存了一份缓存：%s", name, s.Uses)
			case s.Uses == "./.github/actions/go":
				takes++
			}
		}
	}
	if !slices.Equal(saves, []string{"go"}) || takes < 5 {
		t.Errorf("存 Go 缓存的是 %v，只取的有 %d 个", saves, takes)
	}
	b, err := os.ReadFile("../../.github/actions/go/action.yml")
	if err != nil {
		t.Fatal(err)
	}
	if action := string(b); !strings.Contains(action, "\n        cache: false\n") || !strings.Contains(action, "uses: actions/cache/restore@") || strings.Contains(action, "uses: actions/cache@") {
		t.Error("只取不存的那个动作也在存")
	}
}
