package nodemetrics

import (
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent/nodemetrics/readset"
)

// 集群里的节点与外面的机器看同样的文件系统、同样的几项：给节点的参数外面的机器都有，只多脚本要的几个；
// 不一样的话，同一块盘在两张表里会是两个数
func TestLibraryFlags_MachinesSeeWhatNodesSee(t *testing.T) {
	paths := Paths{Proc: "/proc", Sys: "/sys", Root: "/"}
	node := (&Config{Paths: paths}).libraryFlags()
	hidden := 0
	for _, flag := range node {
		if strings.HasPrefix(flag, "--collector.filesystem.mount-points-exclude=^/(") || strings.HasPrefix(flag, "--collector.filesystem.fs-types-exclude=^(") {
			hidden++
		}
	}
	if hidden != 2 {
		t.Fatalf("哪些文件系统不看没有写明：%q", node)
	}
	machine := (&Config{Paths: paths, Read: readset.Machine, Runs: "/runs/*"}).libraryFlags()
	if scripts := (&Config{Paths: paths, Read: readset.Scripts, Runs: "/runs/*"}).libraryFlags(); !slices.Equal(machine, scripts) {
		t.Errorf("同一个进程里的两种读法，参数要一样：\n%q\n%q", machine, scripts)
	}
	for _, flag := range node {
		if !slices.Contains(machine, flag) {
			t.Errorf("外面的机器少了 %s", flag)
		}
	}
	more := slices.DeleteFunc(slices.Clone(machine), func(flag string) bool { return slices.Contains(node, flag) })
	if want := []string{"--collector.systemd.unit-include=.+[.](service|timer)", "--collector.textfile.directory=/runs/*", "--collector.os", "--collector.systemd", "--collector.textfile"}; !slices.Equal(more, want) {
		t.Errorf("多出来的 %q", more)
	}
}
