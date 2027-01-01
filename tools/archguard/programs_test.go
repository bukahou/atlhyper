package archguard

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// programs 各个程序自己的文件夹，互相不引用。站点的在两处（atlhyper_agent_v2 与 atlhyper_station），它们之间也一样
var programs = []string{masterDir, "atlhyper_agent_v2", "atlhyper_station", "atlhyper_agent"}

// sharedByPrograms 几个程序共用的放在这里；它们也不引用任何一个程序，不然等于绕一圈又用上了
var sharedByPrograms = []string{"common", "model_v3"}

// programExceptions 允许的例外：哪个程序可以用别的程序的哪一个包，与为什么
var programExceptions = map[packageUse]string{
	{from: masterDir, to: "atlhyper_agent/machineconfig"}: "给早先装法的机器写采集器的配置；没有这种机器了就去掉",
}

// 文件夹或模块名对不上时什么都查不到，也就什么都不报；低于这两个数就算没查成
const (
	minProgramFiles = 3
	minProgramUses  = 1000
)

// topFolder 仓根下面的哪个文件夹
func topFolder(path string) string {
	top, _, _ := strings.Cut(path, "/")
	return top
}

// crossings 哪些源文件用了别的程序的包，每条写清怎么办；例外里没有人用的也报
func crossings(sources []sourceFile, exceptions map[packageUse]string) []string {
	var out []string
	needed := map[packageUse]bool{}
	for _, source := range sources {
		from := topFolder(source.path)
		for _, to := range source.uses {
			if program := topFolder(to); program == from || !slices.Contains(programs, program) {
				continue
			}
			use := packageUse{from: from, to: to}
			if _, ok := exceptions[use]; ok {
				needed[use] = true
				continue
			}
			out = append(out, fmt.Sprintf("%s 用了 %s：几个程序互不引用，不然改一个、另一个也要重新构建。把两边都要的那几个类型、常量或函数挪到 common 或 model_v3", source.path, to))
		}
	}
	for use := range exceptions {
		if !needed[use] {
			out = append(out, fmt.Sprintf("%s 已经不用 %s 了：把 programExceptions 里的这一行删掉", use.from, use.to))
		}
	}
	slices.Sort(out)
	return out
}

func TestPrograms_DoNotUseEachOther(t *testing.T) {
	var sources []sourceFile
	total := 0
	for _, dir := range slices.Concat(programs, sharedByPrograms) {
		files := readSources(t, dir)
		if len(files) < minProgramFiles {
			t.Fatalf("%s 下面只找到 %d 个源文件，查的地方不对", dir, len(files))
		}
		for _, file := range files {
			total += len(file.uses)
		}
		sources = append(sources, files...)
	}
	if total < minProgramUses {
		t.Fatalf("只找到 %d 条对本仓的引用，查的地方不对", total)
	}
	for _, c := range crossings(sources, programExceptions) {
		t.Error(c)
	}
}

func TestCrossings(t *testing.T) {
	allowed := packageUse{from: masterDir, to: "atlhyper_agent/machineconfig"}
	exceptions := map[packageUse]string{allowed: "例外"}
	tests := []struct {
		name string
		path string
		to   string
		want []string // 报的那一条里要有的字；空 = 不该报
	}{
		{"用自己的", "atlhyper_agent/agent.go", "atlhyper_agent/config", nil},
		{"用共用的", "atlhyper_agent_v2/agent.go", "common/logger", nil},
		{"用别的程序的", "atlhyper_agent/agent.go", "atlhyper_station/embedded", []string{"atlhyper_agent/agent.go 用了 atlhyper_station/embedded", "挪到 common 或 model_v3"}},
		{"名字开头一样的是两个程序", "atlhyper_agent/podintake/gate.go", "atlhyper_agent_v2/repository", []string{"用了 atlhyper_agent_v2/repository"}},
		{"用别的程序最外面的包", "atlhyper_station/separate/collector.go", "atlhyper_agent_v2", []string{"用了 atlhyper_agent_v2"}},
		{"共用的用了程序的", "common/logger/logger.go", "atlhyper_master/self/config", []string{"common/logger/logger.go 用了 atlhyper_master/self/config"}},
		{"例外只放行那一个包", masterDir + "/machines/service.go", "atlhyper_agent/replace", []string{"用了 atlhyper_agent/replace"}},
		{"例外只放行那一个程序", "atlhyper_station/separate/collector.go", allowed.to, []string{"用了 atlhyper_agent/machineconfig"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sources := []sourceFile{{path: masterDir + "/machines/service.go", uses: []string{allowed.to}}, {path: tt.path, uses: []string{tt.to}}}
			got := crossings(sources, exceptions)
			if len(tt.want) == 0 {
				if len(got) > 0 {
					t.Errorf("不该报：%v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("应只报一条，报了 %d 条：%v", len(got), got)
			}
			for _, part := range tt.want {
				if !strings.Contains(got[0], part) {
					t.Errorf("报的是 %q，里面没有 %q", got[0], part)
				}
			}
		})
	}
	if got := crossings(nil, exceptions); len(got) != 1 || !strings.Contains(got[0], "已经不用") {
		t.Errorf("没有人用的例外应当报出来：%v", got)
	}
}
