// AtlHyper Station 入口程序
//
// Station 是集群里存放与处理观测数据的那一个 Pod，里面三个容器：
//
//	┌──────────────────────── Station（一个 Pod）────────────────────────┐
//	│ 采集器（collect） ──写──> ClickHouse（官方） <──查── 壳（不带参数） │
//	└───────^──────────────────────────────────────────────────┬─────────┘
//	        │ 应用的链路、日志、指标                            │ 快照、指令结果
//	                                                            v
//	                                                          Master
//
// 不带参数时跑壳：就是现有的 Agent（atlhyper_agent_v2），环境变量也是它的那一组。
//
// 子命令：
//
//	collect
//	    跑 Station 里那一个采集器：官方的库，配置按环境变量生成、只留在内存里。单独一个容器，吃内存的是它，出了事不把壳带下去。
//	render-collector-config --output <路径>
//	    把同一份配置写成文件就退出：以前的清单里，跑官方采集器的镜像之前先跑它。
//	check-clickhouse-cpu --image <镜像>
//	    ClickHouse 启动之前跑一次：这台机器的 CPU 跑不了这一版时退出码是 1，写清换哪个镜像。
//
// 采集器要的环境变量见 atlhyper_agent_v2/config 的 collector.go。每台机器上的那一个采集器是单独的程序（cmd/atlhyper_agent）。
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	agent "AtlHyper/atlhyper_agent_v2"
	"AtlHyper/common/logger"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

const usage = `用法：
  atlhyper-station
      跑 Station 的壳（配置都来自环境变量）
  atlhyper-station collect
      跑 Station 里那一个采集器（配置都来自环境变量）
  atlhyper-station render-collector-config --output <路径>
      按环境变量生成 Station 里那一个采集器的配置文件
  atlhyper-station check-clickhouse-cpu --image <镜像>
      这台机器的 CPU 跑不跑得了这一版 ClickHouse
`

// run 返回进程的退出码：0 成功，1 做的时候出错，2 命令写错了
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		if err := agent.RunFromEnv(context.Background()); err != nil {
			logger.Module("Station").Error("Station 退出", "err", err)
			return 1
		}
		return 0
	}
	switch args[0] {
	case "collect":
		return collect(args[1:], stderr)
	case "render-collector-config":
		return renderCollectorConfig(args[1:], stdout, stderr)
	case "check-clickhouse-cpu":
		return checkClickhouseCPU(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "不认识的子命令 %q\n%s", args[0], usage)
	return 2
}
