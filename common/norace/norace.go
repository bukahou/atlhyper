// Package norace 给测试用：带着竞态检测（-race）编译时慢几十倍，与并发无关的大量模拟改在另起的、不带竞态检测的 go test 里放。
//
// 流水线上只跑一遍 go test -race，靠它既查竞态、又不漏掉这些模拟。
package norace

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// rerunLimit 另起的那一次最多跑多久
const rerunLimit = 8 * time.Minute

// Enabled 这一次是不是带着竞态检测编译的
const Enabled = raceEnabled

// Rerun 带着竞态检测时，在当前包里另起一次不带的 go test 只跑 name 这一个测试，失败就算这里失败，并返回 true；
// 不带时什么都不做，返回 false
func Rerun(t *testing.T, name string) bool {
	t.Helper()
	if !Enabled {
		return false
	}
	ctx, cancel := context.WithTimeout(t.Context(), rerunLimit)
	defer cancel()
	out, err := exec.CommandContext(ctx, "go", "test", "-race=false", "-count=1", "-run", "^"+name+"$", ".").CombinedOutput()
	if err != nil {
		t.Errorf("不带竞态检测的 %s：%v\n%s", name, err, out)
	}
	return true
}
