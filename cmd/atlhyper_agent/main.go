// AtlHyper Agent 入口程序：每台机器一个，读这台机器的情况推给 Station。
//
// 没有参数，配置都来自环境变量，见 atlhyper_station/config/agent_collector.go。
// 和 atlhyper_agent_v2 不是一回事：那是 Station 的壳。
package main

import (
	"context"
	"fmt"
	"os"

	agent "AtlHyper/atlhyper_agent"
)

func main() {
	if len(os.Args) > 1 {
		fmt.Fprintf(os.Stderr, "不认识的参数 %q：atlhyper-agent 没有参数，配置都来自环境变量\n", os.Args[1])
		os.Exit(2)
	}
	if err := agent.RunFromEnv(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "Agent 退出：", err)
		os.Exit(1)
	}
}
