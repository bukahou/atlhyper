// AtlHyper Agent 入口程序：每台机器一个，读这台机器的情况往外送。
//
//	atlhyper-agent          集群里的一台节点，推给 Station；配置都来自环境变量，见 atlhyper_station/config/agent_collector.go
//	atlhyper-agent machine  不在 K8s 里的一台机器，送给主控；由安装脚本装成 systemd 的服务，见 atlhyper_agent/outside
//	atlhyper-agent replace  同样在那样的机器上：把上面那个服务的程序换成新的一版，要 root，由 systemd 在有请求时起，见 atlhyper_agent/replace
//	atlhyper-agent update [--remote-updates | --no-remote-updates]  人在那样的机器上用 root 跑：从主控拿安装脚本，核对过签名再跑，见 atlhyper_agent/reinstall
//	atlhyper-agent named-files  安装脚本用 root 跑：标准输入一行一条要读的日志文件，写出准许读哪些的名单，见 atlhyper_agent/namedfiles
//	atlhyper-agent [machine] can-read <路径>...  关进与跑起来时一样的样子里，说这几个路径读不读得到；环境变量也要一样
//	atlhyper-agent disks  外面的机器上：问每块盘的健康，写成一个文件就退出，要 root，由 systemd 的定时器每小时起一次，见 atlhyper_agent/diskhealth
//	atlhyper-agent node-disks  同样的事，在集群的节点上：一个要特权的容器，每小时一遍
//	atlhyper-agent version  是哪一版
//
// 和 atlhyper_agent_v2 不是一回事：那是 Station 的壳。
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	agent "AtlHyper/atlhyper_agent"
	"AtlHyper/atlhyper_agent/diskhealth"
	"AtlHyper/atlhyper_agent/namedfiles"
	"AtlHyper/atlhyper_agent/outside"
	"AtlHyper/atlhyper_agent/reinstall"
	"AtlHyper/atlhyper_agent/replace"
	"AtlHyper/atlhyper_agent/sight"
	"AtlHyper/common/buildinfo"
)

func main() {
	var err error
	switch args := os.Args[1:]; {
	case len(args) == 0:
		err = agent.RunFromEnv(context.Background())
	case len(args) == 1 && args[0] == "machine":
		err = runOutside()
	case len(args) > 1 && args[0] == "can-read":
		if err = agent.Narrow(); err == nil {
			err = canRead(args[1:])
		}
	case len(args) > 2 && args[0] == "machine" && args[1] == "can-read":
		var settings outside.Settings
		if settings, err = outside.LoadSettings(); err == nil {
			outside.Narrow(context.Background(), settings)
			err = canRead(args[2:])
		}
	case len(args) == 1 && args[0] == "replace":
		err = replace.Run(context.Background())
	case len(args) > 0 && args[0] == "update":
		os.Exit(runInstallScript(args[1:]))
	case len(args) == 1 && args[0] == "named-files":
		err = drawNamedFiles()
	case len(args) == 1 && args[0] == "disks":
		err = diskhealth.Run()
	case len(args) == 1 && args[0] == "node-disks":
		err = keepReadingDisks()
	case len(args) == 1 && args[0] == "version":
		fmt.Println(buildinfo.Version())
	default:
		fmt.Fprintf(os.Stderr, "不认识的参数 %q：只有 machine、can-read、replace、update、named-files、disks、node-disks 与 version，配置都来自环境变量\n", args)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Agent 退出：", err)
		os.Exit(1)
	}
}

// runInstallScript 返回退出码。说的话与安装脚本一样用英文
func runInstallScript(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	code, err := reinstall.Run(ctx, args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nNot run: %v\n  Nothing on this machine was changed.\n", err)
		return 1
	}
	return code
}

func keepReadingDisks() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return diskhealth.KeepOnNode(ctx)
}

func drawNamedFiles() error {
	content, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	patterns := strings.FieldsFunc(string(content), func(r rune) bool { return r == '\n' })
	_, err = io.WriteString(os.Stdout, namedfiles.EncodeList(namedfiles.Draw(patterns)))
	return err
}

func runOutside() error {
	settings, err := outside.LoadSettings()
	if err != nil {
		return err
	}
	view := outside.Narrow(context.Background(), settings)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return outside.Run(ctx, settings, view)
}

// canRead 一行一个：yes 或 no，路径，读不到的是为什么
func canRead(paths []string) error {
	for _, path := range paths {
		answer := "yes " + path
		if err := sight.CanRead(path); err != nil {
			answer = "no " + path + ": " + err.Error()
		}
		if _, err := fmt.Println(answer); err != nil {
			return err
		}
	}
	return nil
}
