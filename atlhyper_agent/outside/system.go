package outside

import (
	"runtime"

	"AtlHyper/atlhyper_agent/nodemetrics/mac"
	"AtlHyper/model_v3/machine"
)

// system 这台是什么系统，收得了哪几样
type system struct {
	name, model string // 报给主控的；Linux 的不写，与早先的程序报的一样
	// ownOnly 只收得了机器自己的指标与点名的文件：脚本、系统日志、容器、应用送来的都不收，主控要的话报 machine.ReadUnsupported
	ownOnly bool
}

func thisSystem() system {
	if runtime.GOOS == machine.SystemMac {
		return system{name: machine.SystemMac, model: mac.Model(), ownOnly: true}
	}
	return system{}
}
