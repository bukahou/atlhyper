// Package realmac 在一台 Mac 上真的装一遍外面的机器用的 Agent：照页面给的命令装上，指标与点名的日志到主控，断开一阵补传，
// 从网页更新、换回来，关机重启，拿掉之后什么都不剩。
//
// 主控直接编出来，跑在这台 Mac 上；这里没有 Station，由测试按它与主控的协议把数据取走（station_test.go）。
// 要的几样东西由 build.sh 编好。只在流水线里跑（test.yml 的「install on macOS」）：它会真的往系统里装东西。
package realmac
