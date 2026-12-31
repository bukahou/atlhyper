// Package mac Mac 上官方的 node_exporter 库读出来的，换成与 Linux 一样的名字与意思：Station 的查询、页面、检测认的是 Linux 的那一套。
//
// 换不出来的不送（PSI、等待时间、换页、systemd……），主控按「这台是 Mac」说明没有这一项（model_v3/metrics 的 NodeMetrics）。
//
//	linux.go    入口：一份读数进来，换好了出去
//	memory.go   可用内存照「活动监视器」的算法
//	disks.go    APFS 的几个卷共用一块空间，只算一次；磁盘映像（iOS 模拟器的运行环境、安装包）不算
//	layout.go   哪些是真的盘、哪个容器在哪块盘上：问 diskutil
//	network.go  只看物理网卡；连没连着、多快另读
//	thermal.go  几十个温度传感器只留处理器与闪存各自最热的
//	facts_darwin.go  向系统要的几样。别的文件都不碰系统，在哪里都能测
package mac
