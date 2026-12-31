//go:build linux

package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// 人在机器上跑的那一条接上了：没有 root 的当场说，说得出什么都没有变，退出码不是 0
func TestUpdate_SaysWhyItDoesNotRun(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("要用普通用户跑")
	}
	for _, args := range [][]string{{"update"}, {"update", "--remove"}} {
		command := exec.Command(os.Args[0], args...)
		command.Env = append(os.Environ(), asProgram+"=1")
		out, err := command.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "Not run: ") || !strings.Contains(string(out), "Nothing on this machine was changed.") {
			t.Errorf("%v：%v\n%s", args, err, out)
		}
	}
}
