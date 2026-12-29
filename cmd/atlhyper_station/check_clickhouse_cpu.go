package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// ClickHouse 26.6 起官方的 x86 镜像按 x86-64-v3 编译（要 AVX2），在更老的 CPU 上一起来就因为不认识的指令退出，日志里什么都没有。
// 官方另有一种不要 AVX2 的程序（amd64compat），但只能单独下载，没有对应的镜像；所以给的办法是换回 26.6 之前的长期支持版
const (
	needsV3Major, needsV3Minor = 26, 6
	lastWithoutV3              = "docker.io/clickhouse/clickhouse-server:26.3"
)

// v3Flags x86-64-v3 要的指令在 /proc/cpuinfo 里的名字（abm 是 LZCNT）
var v3Flags = []string{"avx", "avx2", "bmi1", "bmi2", "f16c", "fma", "abm", "movbe"}

// imageVersion 镜像标签开头的主次版本
var imageVersion = regexp.MustCompile(`:(\d+)\.(\d+)(?:[.-][^/]*)?$`)

const cpuInfoPath = "/proc/cpuinfo"

// checkClickhouseCPU 子命令 check-clickhouse-cpu：返回退出码，意思同 run
func checkClickhouseCPU(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("check-clickhouse-cpu", flag.ContinueOnError)
	flags.SetOutput(stderr)
	image := flags.String("image", "", "要装的 ClickHouse 镜像")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if *image == "" || flags.NArg() > 0 {
		fmt.Fprintln(stderr, "要带 --image <ClickHouse 的镜像>，不要别的参数")
		return 2
	}
	info := ""
	if runtime.GOARCH == "amd64" {
		content, err := os.ReadFile(cpuInfoPath)
		if err != nil { // 看不到就不拦：多半是能跑的
			fmt.Fprintf(stderr, "读不到 %s，不核对 CPU：%v\n", cpuInfoPath, err)
			return 0
		}
		info = string(content)
	}
	message, ok := judgeClickhouseCPU(*image, runtime.GOARCH, info)
	if !ok {
		fmt.Fprintln(stderr, message)
		return 1
	}
	fmt.Fprintln(stdout, message)
	return 0
}

// judgeClickhouseCPU 这个镜像在这台机器上跑不跑得了；认不出版本的（自己的镜像、只写摘要的）不拦，只说一声
func judgeClickhouseCPU(image, arch, cpuInfo string) (message string, ok bool) {
	if arch != "amd64" {
		return "不是 x86 的 CPU，不用核对 AVX2", true
	}
	missing := missingFlags(cpuInfo)
	if len(missing) == 0 {
		return "CPU 支持 ClickHouse 要的指令", true
	}
	m := imageVersion.FindStringSubmatch(image)
	if m == nil {
		return fmt.Sprintf("这台机器的 CPU 没有 %s，而从镜像 %s 看不出是哪一版 ClickHouse：%d.%d 起的官方镜像在这里跑不了",
			strings.Join(missing, "、"), image, needsV3Major, needsV3Minor), true
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major < needsV3Major || major == needsV3Major && minor < needsV3Minor {
		return fmt.Sprintf("这台机器的 CPU 没有 %s；这一版 ClickHouse 不需要。⛔ 不要换成 %d.%d 或更新的", strings.Join(missing, "、"), needsV3Major, needsV3Minor), true
	}
	return fmt.Sprintf("The CPU of this machine has no AVX2 (missing: %[1]s). The official ClickHouse images from %[2]d.%[3]d on need it, so %[4]s cannot run here.\n"+
		"Use the last long-term support version that does without: --set station.clickhouse.image=%[5]s, or place the Station on another node with station.nodeSelector.\n"+
		"这台机器的 CPU 没有 AVX2（缺 %[1]s），%[4]s 跑不了：官方镜像从 %[2]d.%[3]d 起都要它。\n"+
		"换成不要它的最后一个长期支持版：--set station.clickhouse.image=%[5]s，或用 station.nodeSelector 把 Station 放到别的机器上。",
		strings.Join(missing, ", "), needsV3Major, needsV3Minor, image, lastWithoutV3), false
}

// missingFlags 缺哪几样；读不出 CPU 的指令表时当都有
func missingFlags(cpuInfo string) (missing []string) {
	for line := range strings.Lines(cpuInfo) {
		name, value, found := strings.Cut(line, ":")
		if !found || strings.TrimSpace(name) != "flags" {
			continue
		}
		have := strings.Fields(value)
		for _, flag := range v3Flags {
			if !slices.Contains(have, flag) {
				missing = append(missing, flag)
			}
		}
		return missing
	}
	return nil
}
