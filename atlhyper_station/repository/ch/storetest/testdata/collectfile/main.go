// 给测试用：用编在 Station 里的采集器跑一份现成的配置，collect 子命令只认环境变量
package main

import (
	"context"
	"fmt"
	"os"

	"AtlHyper/atlhyper_station/collector/embedded"
	"AtlHyper/common/embeddedcollector"
)

func main() {
	content, err := os.ReadFile(os.Args[1])
	if err == nil {
		collector, buildErr := embedded.Program.NewCollector(content, embeddedcollector.StopOnSignals)
		if err = buildErr; err == nil {
			err = collector.Run(context.Background())
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
