package main

import (
	"context"
	"fmt"
	"io"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/collector/otelcol"

	"AtlHyper/atlhyper_station/collector/embedded"
	"AtlHyper/atlhyper_station/collector/separate"
	"AtlHyper/atlhyper_station/config"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/collectorconfig"
	"AtlHyper/common/embeddedcollector"
	"AtlHyper/common/logger"
	"AtlHyper/common/secretdir"
	"AtlHyper/model_v3/middleware"
)

// stopSeparateWithin 主要那一份停好之后，再等只管中间件的那一份多久
const stopSeparateWithin = 10 * time.Second

// collect 子命令 collect：一直跑到收到停止信号，手里的写完才退出。返回退出码，意思同 run。
//
// 一个进程里两份采集器：主要的那一份，与只管中间件的那一份。后一份换了账号自己重起，前一份不断
func collect(args []string, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintf(stderr, "多出来的参数：%q\n", args)
		return 2
	}
	params, err := config.LoadCollectorParams()
	if err != nil {
		fmt.Fprintf(stderr, "采集器要的环境变量不对：\n%v\n", err)
		return 1
	}
	params.InMemory, params.ClickHouse.Password = true, config.ClickHousePassword()
	content, err := collectorconfig.Render(params) // ⛔ 密码就在里面：不打印、不写成文件
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	collector, err := embedded.Program.NewCollector(content, embeddedcollector.StopOnSignals)
	if err != nil {
		fmt.Fprintf(stderr, "采集器退出：%v\n", err)
		return 1
	}
	logger.Module("Station").Info("采集器启动", "version", buildinfo.Version(), "collector", embeddedcollector.LibraryVersion())
	stopSeparate := keepMiddleware(params, func() bool { return collector.GetState() == otelcol.StateRunning })
	err = collector.Run(context.Background())
	stopSeparate()
	if err != nil {
		fmt.Fprintf(stderr, "采集器退出：%v\n", err)
		return 1
	}
	return 0
}

// keepMiddleware 另起只管中间件的那一份；ready 之后才起：表由主要那一份先建好。返回的那个等它停好
func keepMiddleware(params collectorconfig.StationParams, ready func() bool) (stop func()) {
	if !params.Scrape.Middleware {
		return func() {}
	}
	from, _ := config.MiddlewareAccountDirs()
	one := separate.Collector{
		Name:   "middleware",
		Ready:  ready,
		Config: func() ([]byte, error) { return middlewareContent(params, from) },
		Start: func(ctx context.Context, content []byte) error {
			collector, err := embedded.Program.NewCollector(content, embeddedcollector.StopByCaller)
			if err != nil {
				return err
			}
			return collector.Run(ctx)
		},
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM) // 与主要那一份同时开始停
	done := make(chan struct{})
	go func() { defer close(done); one.Keep(ctx) }()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(stopSeparateWithin):
		}
	}
}

// middlewareContent 照用户现在放着的账号生成。账号没有读全时配置照样给，带着错误：起来时先用得上的，换的时候等读全
func middlewareContent(params collectorconfig.StationParams, dir string) ([]byte, error) {
	values, _, unread := secretdir.Read(dir)
	params.Accounts.List, _ = middleware.ParseAccounts(values)
	content, err := collectorconfig.Render(collectorconfig.MiddlewareParams{StationParams: params})
	if err != nil {
		return nil, err
	}
	return content, unread
}
