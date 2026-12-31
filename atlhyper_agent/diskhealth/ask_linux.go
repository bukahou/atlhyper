package diskhealth

import (
	"log/slog"

	"github.com/anatol/smart.go"
)

// realDisks 用库去问。库只打开设备文件来读；它发哪几种命令由测试核对
type realDisks struct{ log *slog.Logger }

func (r realDisks) awake(path string) (bool, error) {
	awake, err := askPowerMode(path)
	if err != nil {
		r.log.Info("问不出这块盘睡没睡", "disk", path, "err", err)
	}
	return awake, err
}

func (r realDisks) ata(d drive) (*Health, string, Reason) {
	disk, err := smart.OpenSata(d.path)
	if err != nil {
		return nil, "", r.refused(d, err)
	}
	defer disk.Close()
	var answers ataAnswers
	if answers.identity, err = disk.Identify(); err != nil {
		return nil, "", r.refused(d, err)
	}
	if answers.attributes, err = disk.ReadSMARTData(); err != nil {
		return nil, "", r.refused(d, err)
	}
	if answers.thresholds, err = disk.ReadSMARTThresholds(); err != nil {
		answers.thresholds = nil // 新的规范里不再要求有
	}
	if statistics, err := disk.ReadStatistics(); err == nil {
		answers.statistics = statistics
	}
	health, reason := answers.health(d)
	return health, answers.identity.ModelNumber(), reason
}

func (r realDisks) nvme(d drive) (*Health, Reason) {
	disk, err := smart.OpenNVMe(d.path)
	if err != nil {
		return nil, r.refused(d, err)
	}
	defer disk.Close()
	log, err := disk.ReadSMART()
	if err != nil {
		return nil, r.refused(d, err)
	}
	return nvmeHealth(log)
}

func (r realDisks) refused(d drive, err error) Reason {
	r.log.Info("这块盘读不到", "disk", d.path, "err", err)
	return Refused
}
