// cmd/atlhyper_master_v2/main.go
// Master V2 启动入口
package main

import (
	"context"
	"os"

	"AtlHyper/atlhyper_master/commands/accountcommand"
	"AtlHyper/atlhyper_master/commands/command"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master_v2"
	"AtlHyper/common/logger"
)

var log = logger.Module("Master")

func main() {
	// 带参数 = 子命令：不启动主控。备份与还原也不需要主控的其他配置
	if args := os.Args[1:]; len(args) > 0 {
		if args[0] == accountcommand.ResetPassword {
			os.Exit(accountcommand.Run(args[1:], os.Stdout, os.Stderr))
		}
		os.Exit(command.Run(args, os.Stdout, os.Stderr))
	}

	// 加载配置（优先，日志配置也在其中）
	config.LoadConfig()

	// 初始化日志（使用配置中的设置）
	logger.Init(logger.Config{
		Level:  config.GlobalConfig.Log.Level,
		Format: config.GlobalConfig.Log.Format,
	})

	log.Info("AtlHyper Master V2 starting...")

	// 创建 Master 实例
	master, err := atlhyper_master_v2.NewMaster()
	if err != nil {
		log.Error("创建 Master 失败", "err", err)
		os.Exit(1)
	}

	// 运行 Master
	if err := master.Run(context.Background()); err != nil {
		log.Error("Master 运行错误", "err", err)
		os.Exit(1)
	}
}
