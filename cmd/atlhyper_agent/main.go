// AtlHyper Agent 入口程序：每台机器一个，读这台机器的情况往外送。
//
//	atlhyper-agent          集群里的一台节点，推给 Station；配置都来自环境变量，见 atlhyper_station/config/agent_collector.go
//	atlhyper-agent machine  不在 K8s 里的一台机器，送给主控；由安装脚本装成 systemd 的服务，见 atlhyper_agent/outside
//	atlhyper-agent replace  同样在那样的机器上：把上面那个服务的程序换成新的一版，要 root，由 systemd 在有请求时起，见 atlhyper_agent/replace
//	atlhyper-agent version  是哪一版
//
// 和 atlhyper_agent_v2 不是一回事：那是 Station 的壳。
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	agent "AtlHyper/atlhyper_agent"
	"AtlHyper/atlhyper_agent/outside"
	"AtlHyper/atlhyper_agent/replace"
	"AtlHyper/common/buildinfo"
)

func main() {
	var err error
	switch args := os.Args[1:]; {
	case len(args) == 0:
		err = agent.RunFromEnv(context.Background())
	case len(args) == 1 && args[0] == "machine":
		err = runOutside()
	case len(args) == 1 && args[0] == "replace":
		err = replace.Run(context.Background())
	case len(args) == 1 && args[0] == "version":
		fmt.Println(buildinfo.Version())
	default:
		fmt.Fprintf(os.Stderr, "不认识的参数 %q：只有 machine、replace 与 version，配置都来自环境变量\n", args)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Agent 退出：", err)
		os.Exit(1)
	}
}

func runOutside() error {
	settings, err := outside.LoadSettings()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return outside.Run(ctx, settings)
}
