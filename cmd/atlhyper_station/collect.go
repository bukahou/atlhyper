package main

import (
	"context"
	"fmt"
	"io"

	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/atlhyper_station/config"
	"AtlHyper/atlhyper_station/embedded"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/embeddedcollector"
	"AtlHyper/common/logger"
)

// collect 子命令 collect：一直跑到收到停止信号，手里的写完才退出。返回退出码，意思同 run
func collect(args []string, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintf(stderr, "多出来的参数：%q\n", args)
		return 2
	}
	content, err := collectorContent(stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	collector, err := embedded.Program.NewCollector(content, embeddedcollector.StopOnSignals)
	if err == nil {
		logger.Module("Station").Info("采集器启动", "version", buildinfo.Version(), "collector", embeddedcollector.LibraryVersion())
		err = collector.Run(context.Background())
	}
	if err != nil {
		fmt.Fprintf(stderr, "采集器退出：%v\n", err)
		return 1
	}
	return 0
}

// collectorContent 采集器的整份配置，密码就在里面。⛔ 不打印、不写成文件
func collectorContent(stderr io.Writer) ([]byte, error) {
	params, err := config.LoadCollectorParams()
	if err != nil {
		return nil, fmt.Errorf("采集器要的环境变量不对：\n%w", err)
	}
	params.InMemory, params.ClickHouse.Password = true, config.ClickHousePassword()
	from, _ := config.MiddlewareAccountDirs()
	params.Accounts.List = readMiddlewareAccounts(from, stderr)
	return collectorconfig.Render(params)
}
