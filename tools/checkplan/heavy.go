package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// testEvent go test -json 的一行
type testEvent struct {
	Action string
	Test   string
	Output string
}

// failureLines 没过的测试最多打出最后几行
const failureLines = 40

// packageRun 一个包里要跑的几个，与跑出来的结果
type packageRun struct {
	pkg    string
	names  []string
	result map[string]string // 顶层测试的名字 → pass / fail / skip
	output map[string][]string
	loose  []string // 不属于哪个测试的输出：编译不过、超时、崩溃
	err    error
}

// runHeavy 跑这几个：几个包同时跑（用几个核由外面的 GOMAXPROCS 定）。全部真的跑了、过了才算过
func runHeavy(root string, tests []heavyTest, timeout time.Duration, out io.Writer) error {
	var runs []*packageRun
	for _, h := range tests {
		i := slices.IndexFunc(runs, func(r *packageRun) bool { return r.pkg == h.pkg })
		if i < 0 {
			i = len(runs)
			runs = append(runs, &packageRun{pkg: h.pkg, result: map[string]string{}, output: map[string][]string{}})
		}
		runs[i].names = append(runs[i].names, h.name)
	}
	fmt.Fprintf(out, "重的测试 %d 个，在 %d 个包里\n", len(tests), len(runs))
	progress := &progressLog{out: out, began: time.Now(), total: len(tests)}
	var wg sync.WaitGroup
	for _, r := range runs {
		wg.Go(func() { r.run(root, timeout, progress) })
	}
	wg.Wait()
	var wrong []string
	for _, r := range runs {
		wrong = append(wrong, r.problems(out)...)
	}
	if len(wrong) > 0 {
		return errors.New(strings.Join(wrong, "\n"))
	}
	fmt.Fprintf(out, "全过：%d 个，用时 %d 秒\n", len(tests), int(time.Since(progress.began).Seconds()))
	return nil
}

// progressLog 每完成一个写一行：看得出跑到第几个了
type progressLog struct {
	mu          sync.Mutex
	out         io.Writer
	began       time.Time
	done, total int
}

func (p *progressLog) finished(name, action string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.done++
	fmt.Fprintf(p.out, "%4d 秒  %2d/%d  %s  %s\n", int(time.Since(p.began).Seconds()), p.done, p.total, action, name)
}

func (r *packageRun) run(root string, timeout time.Duration, progress *progressLog) {
	cmd := exec.Command("go", "test", "-count=1", "-json", "-timeout", timeout.String(), "-run", "^("+strings.Join(r.names, "|")+")$", r.pkg)
	cmd.Dir = root
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		r.err = err
		return
	}
	cmd.Stderr = cmd.Stdout
	if r.err = cmd.Start(); r.err != nil {
		return
	}
	lines := bufio.NewScanner(stdout)
	lines.Buffer(nil, 16<<20)
	for lines.Scan() {
		var e testEvent
		if json.Unmarshal(lines.Bytes(), &e) != nil {
			r.loose = append(r.loose, lines.Text()) // 编译不过时 go 直接写的字
			continue
		}
		top, _, sub := strings.Cut(e.Test, "/")
		switch {
		case e.Action == "build-output", e.Action == "output" && top == "":
			r.loose = append(r.loose, strings.TrimRight(e.Output, "\n"))
		case e.Action == "output":
			r.output[top] = append(r.output[top], strings.TrimRight(e.Output, "\n"))
		case top != "" && !sub && (e.Action == "pass" || e.Action == "fail" || e.Action == "skip"):
			r.result[top] = e.Action
			progress.finished(top, e.Action)
			if e.Action == "pass" {
				delete(r.output, top)
			}
		}
	}
	r.err = errors.Join(lines.Err(), cmd.Wait())
}

// problems 哪几个没过、被跳过、没跑到；没过的把最后几行打出来
func (r *packageRun) problems(out io.Writer) []string {
	var wrong []string
	for _, name := range r.names {
		switch action := r.result[name]; action {
		case "pass":
			continue
		case "fail", "": // 没有结果：没这个测试，或者跑到一半整个停了
			wrong = append(wrong, fmt.Sprintf("%s 的 %s %s", r.pkg, name, map[string]string{"fail": "没过", "": "没有跑完"}[action]))
		default:
			wrong = append(wrong, fmt.Sprintf("%s 的 %s 被跳过了", r.pkg, name))
		}
		printTail(out, name, r.output[name])
	}
	if r.err != nil {
		printTail(out, r.pkg, r.loose)
		if len(wrong) == 0 {
			wrong = append(wrong, fmt.Sprintf("%s 没跑成：%v", r.pkg, r.err))
		}
	}
	return wrong
}

func printTail(out io.Writer, title string, lines []string) {
	// 进度行（=== RUN 这类）对找原因没用
	lines = slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return strings.HasPrefix(l, "=== ") || strings.TrimSpace(l) == "" })
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(out, "\n—— %s（最后 %d 行）\n%s\n", title, min(len(lines), failureLines), strings.Join(lines[max(0, len(lines)-failureLines):], "\n"))
}
