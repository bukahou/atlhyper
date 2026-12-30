// AtlHyper Station 入口程序
//
// Station 是集群里存放与处理观测数据的那一个 Pod，里面三个容器：
//
//	┌──────────────────────── Station（一个 Pod）────────────────────────┐
//	│  采集器（官方）  ──写──>  ClickHouse（官方）  <──查──  本程序（壳） │
//	└───────^──────────────────────────────────────────────────┬─────────┘
//	        │ 应用的链路、日志、指标                            │ 快照、指令结果
//	                                                            v
//	                                                          Master
//
// 不带参数时跑壳：就是现有的 Agent（atlhyper_agent_v2），环境变量也是它的那一组。
//
// 子命令：
//
//	render-collector-config [--role station|agent] --output <路径>
//	    按环境变量生成采集器的配置文件，写完就退出（采集器启动之前跑一次）。
//	    station（不写时）是 Station 里的那一个采集器，agent 是每台机器上的那一个。
//	check-clickhouse-cpu --image <镜像>
//	    ClickHouse 启动之前跑一次：这台机器的 CPU 跑不了这一版时退出码是 1，写清换哪个镜像。
//	drain-memory
//	    ClickHouse 停之前跑一次：把它内存里还没落盘的数据落完，环境变量与壳的同一组。
//
// 生成配置要的环境变量见 atlhyper_station/config：collector.go（station）、agent_collector.go（agent）。
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	agent "AtlHyper/atlhyper_agent_v2"
	"AtlHyper/common/logger"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

const usage = `用法：
  atlhyper-station
      跑 Station 的壳（配置都来自环境变量）
  atlhyper-station render-collector-config [--role station|agent] --output <路径>
      按环境变量生成采集器的配置文件：station（不写时）是 Station 里的那一个，agent 是每台机器上的那一个
  atlhyper-station check-clickhouse-cpu --image <镜像>
      这台机器的 CPU 跑不跑得了这一版 ClickHouse
  atlhyper-station drain-memory
      停 ClickHouse 之前，把它内存里还没落盘的数据落完
`

// drainLimit 最多等这么久：清单给整个 Pod 的退出留了两分钟
const drainLimit = 40 * time.Second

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
	case "render-collector-config":
		return renderCollectorConfig(args[1:], stdout, stderr)
	case "check-clickhouse-cpu":
		return checkClickhouseCPU(args[1:], stdout, stderr)
	case "drain-memory":
		ctx, cancel := context.WithTimeout(context.Background(), drainLimit)
		defer cancel()
		if err := agent.DrainMemory(ctx); err != nil {
			fmt.Fprintln(stderr, "没有把 ClickHouse 内存里的数据落完：", err)
			return 1
		}
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "不认识的子命令 %q\n%s", args[0], usage)
	return 2
}
