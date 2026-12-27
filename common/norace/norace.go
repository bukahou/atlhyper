// Package norace 重的测试在这里登记：与并发无关的大量模拟，占全部测试用时的一大半，带着竞态检测（-race）还要再慢几十倍。
//
// 登记过的怎么跑：
//   - go test -short：跳过。轻的那一套（推 dev 时 GitHub 上跑的、查竞态的）都带 -short
//   - go run ./tools/checkplan heavy：只跑它们，不带竞态检测，并核对登记的每一个都真的跑了、过了
//   - 直接 go test：照常跑；直接 go test -race：在另起的、不带竞态检测的 go test 里跑，一个包只另起一次
//
// 只靠登记来跳过：别处不许用 testing.Short()，不然会有测试哪边都不跑（tools/checkplan 的测试守着）。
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

// rerunLimit 另起的那一次最多跑多久
const rerunLimit = 13 * time.Minute

// Enabled 这一次是不是带着竞态检测编译的
const Enabled = raceEnabled

// Tests 一个包里重的测试
type Tests struct {
	names []string
	once  sync.Once
	// passed 另起的那一次里通过的；output 它的全部输出
	passed map[string]bool
	output string
}

// Register 登记一个包里重的测试：顶层测试的名字，直接写在参数里（tools/checkplan 从源码里读）；每个包一份，放在包级变量里
func Register(names ...string) *Tests { return &Tests{names: names} }

var passLine = regexp.MustCompile(`(?m)^--- PASS: (\S+) `)

// Rerun 带 -short 时跳过 name 这个测试。带着竞态检测时，看它在另起的那一次里过没过（第一个用到的把登记过的一起跑完），
// 没过就算这里失败，并返回 true。两样都不带时什么都不做，返回 false
func (r *Tests) Rerun(t *testing.T, name string) bool {
	t.Helper()
	if !slices.Contains(r.names, name) {
		t.Fatalf("%s 没有登记（norace.Register），单独跑重的那一次里不会有它", name)
	}
	if testing.Short() {
		t.Skip("重的，单独跑：go run ./tools/checkplan heavy")
	}
	if !Enabled {
		return false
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
