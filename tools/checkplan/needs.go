package main

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// need 重的一样：要跑什么（空 = 不用跑）、为什么
type need struct {
	kind string
	what []string
	why  string
}

const simulationPackage = "./atlhyper_master/scenarios"

// startupDir 主控最外面那个包：只管启动时的先后，模拟集群不从那里走
const startupDir = "atlhyper_master"

// farFromSimulations 模拟集群走不到的：接口与网页、登录、备份、各种外部连接。模拟集群那个包把主控的各部分都装了起来，
// 按引用关系算全都有关，所以在这里点名排除。
// 只写确定的：带覆盖率真放一遍，除了包级变量的初始化一行都没执行到；检测那条路也没有引用它们（这一条有测试核对）。拿不准的不写 = 改了就跑
var farFromSimulations = []string{
	"atlhyper_master/auth/apitoken", "atlhyper_master/auth/programaccess", "atlhyper_master/auth/externallogin", "atlhyper_master/auth/session",
	"atlhyper_master/store/backup", "atlhyper_master/commands/backup", "atlhyper_master/capacity", "atlhyper_master/api/gateway", "atlhyper_master/shared/clientip", "atlhyper_master/code/github",
	"atlhyper_master/intake/hourstats", "atlhyper_master/investigate/mcpserver", "atlhyper_master/services/profiles", "atlhyper_master/api/webui",
}

// farFromPages 浏览器测试碰不到的：页面要的接口数据都由假后端给，主控只给网页本身。
// 主控的其余部分改了也要能启动，那由启动这一层（主控根目录、wiring、cmd、config）的改动来触发；没写的一律当成有关
var farFromPages = []string{
	"atlhyper_agent", "atlhyper_station", "cmd/atlhyper_agent", "cmd/atlhyper_station", "model", "atlhyper_master/api/gateway/handler",
	"tools", "deploy", "docs", ".github", ".gitignore", "common/norace", "common/collectorconfig", "common/metricnames",
}

// pageSide 主控里给网页、启动自己的那几处：别的子目录改了，网页不受影响
var pageSide = []string{"atlhyper_master/api/webui", "atlhyper_master/api/gateway", "atlhyper_master/shared/clientip", "atlhyper_master/self/config", "atlhyper_master/wiring"}

// testedFrom 除了自己的测试，还由别的包的测试守着的包：改了它的程序，那几个包也跑。
// 接线的子包由真的启动一遍的测试（最外面那个包）与模拟集群的台子两边用着
var testedFrom = map[string][]string{"atlhyper_master/wiring": {startupDir, "atlhyper_master/scenarios"}}

// needsOf 改了这些文件，重的几样各要跑什么
func needsOf(root string, files []string) ([]need, error) {
	heavy, err := heavyPackagesFor(root, files)
	if err != nil {
		return nil, err
	}
	replay := need{kind: "replay", why: "模拟集群不用跑"}
	if slices.Contains(heavy.what, simulationPackage) {
		replay.what, replay.why = []string{"yes"}, "模拟集群要跑"
	}
	return []need{heavy, replay, racePackagesFor(root, files), browserFor(files)}, nil
}

func under(file string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(d string) bool { return file == d || strings.HasPrefix(file, d+"/") })
}

func isModuleFile(file string) bool { return file == "go.mod" || file == "go.sum" }

// heavyPackagesFor 登记了重的测试的包里，哪几个受影响：按引用关系算，自己与它引用到的任何一个包里有文件变了就算
func heavyPackagesFor(root string, files []string) (need, error) {
	n := need{kind: "heavy", why: "没改到它们用到的代码"}
	tests, err := registeredHeavy(root)
	if err != nil {
		return n, err
	}
	var reasons []string
	for _, pkg := range slices.Compact(mapped(tests, func(h heavyTest) string { return h.pkg })) {
		used, err := packagesUsedBy(root, pkg)
		if err != nil {
			return n, err
		}
		own := strings.TrimPrefix(pkg, "./")
		i := slices.IndexFunc(files, func(f string) bool {
			switch dir := packageDirOf(root, f); {
			case isModuleFile(f):
				return true
			case strings.HasSuffix(f, "_test.go") && dir != own: // 别的包自己的测试
				return false
			case pkg == simulationPackage && under(f, farFromSimulations):
				return false
			case pkg == simulationPackage && dir == startupDir && path.Dir(f) != startupDir: // 下面整个删掉的包也归到最外面那个包，说不准是哪一组的
				return true
			default:
				return used[dir]
			}
		})
		if i >= 0 {
			n.what = append(n.what, pkg)
			reasons = append(reasons, fmt.Sprintf("%s 因为 %s", pkg, files[i]))
		}
	}
	if len(reasons) > 0 {
		n.why = strings.Join(reasons, "；")
	}
	return n, nil
}

// packagesUsedBy 这个包连同测试引用到的本仓库的包，写成相对 root 的目录
func packagesUsedBy(root, pkg string) (map[string]bool, error) {
	cmd := exec.Command("go", "list", "-deps", "-test", "-f", "{{if .Module}}{{if .Module.Main}}{{.Dir}}{{end}}{{end}}", pkg)
	cmd.Dir, cmd.Stderr = root, os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("列出 %s 引用的包: %w", pkg, err)
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for dir := range strings.FieldsSeq(string(out)) {
		rel, err := filepath.Rel(base, dir)
		if err != nil {
			return nil, err
		}
		used[filepath.ToSlash(rel)] = true
	}
	return used, nil
}

// packageDirOf 这个文件归哪个包：往上找第一个有 Go 源文件的目录（testdata、模板、整个删掉的包归上一层），没有时是空
func packageDirOf(root, file string) string {
	for dir := path.Dir(file); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if hasGoFiles(filepath.Join(root, dir), ".go") {
			return dir
		}
	}
	return ""
}

func hasGoFiles(dir, suffix string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && slices.ContainsFunc(entries, func(e os.DirEntry) bool { return !e.IsDir() && strings.HasSuffix(e.Name(), suffix) })
}

// racePackagesFor 竞态检测只查改到的包（有测试的）；全部的包在推 main 时查
func racePackagesFor(root string, files []string) need {
	n := need{kind: "race", why: "没改到有测试的 Go 包"}
	for _, f := range files {
		dirs := []string{path.Dir(f)}
		if !strings.HasSuffix(f, "_test.go") {
			dirs = append(dirs, testedFrom[dirs[0]]...)
		}
		for _, dir := range dirs {
			if strings.HasSuffix(f, ".go") && dir != "." && hasGoFiles(filepath.Join(root, dir), "_test.go") {
				n.what = append(n.what, "./"+dir)
			}
		}
	}
	slices.Sort(n.what)
	if n.what = slices.Compact(n.what); len(n.what) > 0 {
		n.why = "改到了这几个包"
	}
	return n
}

// browserFor 改到页面、接口规格、主控给网页或启动自己的那一层时，全部浏览器测试跑一遍
func browserFor(files []string) need {
	for _, f := range files {
		switch {
		case strings.HasSuffix(f, "_test.go"), strings.HasSuffix(f, ".test.ts"), strings.HasSuffix(f, ".test.tsx"), strings.HasSuffix(f, ".md"), under(f, farFromPages):
		case strings.Count(f, "/") > 1 && under(f, []string{"atlhyper_master"}) && !under(f, pageSide):
		default:
			return need{"browser", []string{"yes"}, "因为 " + f}
		}
	}
	return need{"browser", nil, "没改到页面、接口规格与主控给网页的那一层"}
}

func mapped[T, U any](in []T, f func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}
