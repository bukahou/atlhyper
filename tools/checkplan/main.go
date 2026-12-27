// checkplan 测试分轻、重：重的有哪些、改了哪些文件要跑哪几样、怎么跑。
//
// 三个阶段：
//   - 开发中：只跑改到的包与页面
//   - 合进 dev 之前：重的按改到的跑一次（needs 说要跑哪几样）
//   - 推 dev：GitHub 上只跑轻的（go test -short），同时打镜像；推 main、PR 到 main：全部都跑（.github/workflows/test.yml）
//
// 重的有四样：登记在 common/norace 的 Go 测试（模拟集群、数据库一版一版升级）、随机情形大批重放、竞态检测、浏览器测试。
//
// 用法（在仓库根目录）：
//
//	git diff --name-only --no-renames origin/dev HEAD | go run ./tools/checkplan needs
//	go run ./tools/checkplan heavy [-shard 1/3] [包…]
//
// needs 每样一行，制表符隔开：哪一样、要跑什么（空 = 不用跑）、为什么。
// heavy 只跑登记过的 Go 测试（不写包 = 全部），一边跑一边报进度；登记的有一个没跑到、被跳过、没过，就算失败。
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const usage = "用法：checkplan needs < 改到的文件，或 checkplan heavy [-shard 1/3] [-timeout 15m] [包…]"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "needs":
		err = printNeeds(os.Stdin, os.Stdout)
	case "heavy":
		err = runHeavyCommand(os.Args[2:])
	default:
		err = fmt.Errorf("不认得 %s。%s", os.Args[1], usage)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "checkplan:", err)
		os.Exit(1)
	}
}

func printNeeds(changedFiles io.Reader, out io.Writer) error {
	var files []string
	lines := bufio.NewScanner(changedFiles)
	for lines.Scan() {
		if f := strings.TrimSpace(lines.Text()); f != "" {
			files = append(files, f)
		}
	}
	if err := lines.Err(); err != nil {
		return err
	}
	needs, err := needsOf(".", files)
	if err != nil {
		return err
	}
	for _, n := range needs {
		fmt.Fprintf(out, "%s\t%s\t%s\n", n.kind, strings.Join(n.what, " "), n.why)
	}
	return nil
}

func runHeavyCommand(args []string) error {
	flags := flag.NewFlagSet("heavy", flag.ExitOnError)
	shard := flags.String("shard", "1/1", "分成几份时跑第几份")
	timeout := flags.Duration("timeout", 15*time.Minute, "一个包最多跑多久")
	_ = flags.Parse(args) // ExitOnError：写错了当场退出
	all, err := registeredHeavy(".")
	if err != nil {
		return err
	}
	picked, err := onlyPackages(all, flags.Args())
	if err != nil {
		return err
	}
	var number, of int
	if n, err := fmt.Sscanf(*shard, "%d/%d", &number, &of); n != 2 || err != nil || number < 1 || number > of {
		return fmt.Errorf("-shard 写成「第几份/一共几份」，如 1/3；得到 %q", *shard)
	}
	return runHeavy(".", splitShards(picked, of)[number-1], *timeout, os.Stdout)
}
