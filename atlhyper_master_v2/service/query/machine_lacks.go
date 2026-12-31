package query

import (
	"AtlHyper/atlhyper_master_v2/machines"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/machine"
)

// lacksOf 那台机器的系统上没有哪几样；还没有报过是什么系统的当成都有
func lacksOf(in *machines.Installed) model.MachineLacks {
	if in == nil || in.System != machine.SystemMac {
		return model.MachineLacks{Collect: []string{}, Measures: []string{}}
	}
	return model.MachineLacks{
		Why:      model.LacksMac,
		Collect:  []string{model.LacksScripts, model.LacksLogs, model.LacksDocker, model.LacksApps},
		Measures: []string{model.LacksMemPressure, model.LacksDiskBusy, model.LacksIOWait, model.LacksNICDrops},
	}
}
