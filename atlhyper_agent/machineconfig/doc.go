// Package machineconfig 不在 K8s 里的机器上，采集器收什么、怎么送：配置都在这里生成。
//
// 分三块，各有各的采集器、各有各的目录：机器自己的（指标、脚本、系统日志、点名的文件）、Docker 的容器、应用送来的。
// 两种用法，要收的与怎么送是同一份：
//
//   - 我们自己的程序 atlhyper-agent（agent.go）：在机器上按主控说的 machine.Plan 生成，直接交给编在里面的采集器
//   - 以前装着、还没有再跑一次命令的机器（official.go）：上面是官方程序，由主控生成好了给它们。⛔ 不加新东西
package machineconfig
