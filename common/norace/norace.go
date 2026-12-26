// Package norace 给测试用：带着竞态检测（-race）编译时慢几十倍，与并发无关的大量模拟改在另起的、不带竞态检测的 go test 里放。
//
// 流水线上只跑一遍 go test -race，靠它既查竞态、又不漏掉这些模拟。一个包只另起一次，登记过的一口气跑完：
// 每另起一次都要重新链接整个测试程序，流水线的机器上要一分多钟。
package norace

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// rerunLimit 另起的那一次最多跑多久。流水线的机器快慢能差一倍；再加上带竞态检测的那一半（慢机器上六七分钟），
// 要装得进流水线给整个包的 20 分钟
const rerunLimit = 13 * time.Minute

// Enabled 这一次是不是带着竞态检测编译的
const Enabled = raceEnabled

// Tests 一个包里要另起的测试
type Tests struct {
	names []string
	once  sync.Once
	// passed 另起的那一次里通过的；output 它的全部输出
	passed map[string]bool
	output string
}

// Register 登记一个包里要另起的测试（顶层测试的名字）；每个包一份，放在包级变量里
func Register(names ...string) *Tests { return &Tests{names: names} }

var passLine = regexp.MustCompile(`(?m)^--- PASS: (\S+) `)

// Rerun 带着竞态检测时，name 这个测试看另起的那一次里过没过（第一个用到的把登记过的一起跑完），没过就算这里失败，并返回 true；
// 不带时什么都不做，返回 false
func (r *Tests) Rerun(t *testing.T, name string) bool {
	t.Helper()
	if !Enabled {
		return false
	}
	if !slices.Contains(r.names, name) {
		t.Fatalf("%s 没有登记（norace.Register），另起的那一次里不会跑它", name)
	}
	r.once.Do(r.run)
	if !r.passed[name] {
		t.Errorf("不带竞态检测的 %s 没过：\n%s", name, r.output)
	}
	return true
}

func (r *Tests) run() {
	ctx, cancel := context.WithTimeout(context.Background(), rerunLimit)
	defer cancel()
	pattern := "^(" + strings.Join(r.names, "|") + ")$"
	out, err := exec.CommandContext(ctx, "go", "test", "-race=false", "-count=1", "-v", "-timeout", rerunLimit.String(), "-run", pattern, ".").CombinedOutput()
	r.output, r.passed = string(out), map[string]bool{}
	if err != nil {
		r.output += fmt.Sprintf("\n%v", err)
	}
	for _, m := range passLine.FindAllStringSubmatch(string(out), -1) {
		r.passed[m[1]] = true
	}
}
