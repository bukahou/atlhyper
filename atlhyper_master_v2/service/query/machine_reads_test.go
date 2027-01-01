package query

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/machines"
)

// 装的时候各样读不读得了：没有要收的、旧的安装脚本不报的不写；容器的日志不写成文件的单说
func TestReadsOf(t *testing.T) {
	for name, tc := range map[string]struct {
		in   *machines.Installed
		want []model.MachineRead
	}{
		"还没有装过": {nil, []model.MachineRead{}},
		"只收指标":  {&machines.Installed{Timers: machines.ReadOK}, []model.MachineRead{{What: "timers", State: "ok"}}},
		"各样都有": {&machines.Installed{Timers: machines.ReadDenied, Logs: machines.ReadOK, Docker: machines.ReadOK, DockerLogs: "journald", Files: []machines.FileState{{Path: "/srv/a.log", State: machines.ReadMissing}}},
			[]model.MachineRead{{What: "timers", State: "denied"}, {What: "logs", State: "ok"}, {What: "docker", State: "ok"}, {What: "container_logs", State: "driver"}, {What: "file", Path: "/srv/a.log", State: "missing"}}},
		"Docker 用不了的不说它的日志": {&machines.Installed{Docker: machines.ReadDenied}, []model.MachineRead{{What: "docker", State: "denied"}}},
		"容器的日志写成文件":         {&machines.Installed{Docker: machines.ReadOK, DockerLogs: "json-file"}, []model.MachineRead{{What: "docker", State: "ok"}, {What: "container_logs", State: "ok"}}},
		"那台的系统上收不了的单说":      {&machines.Installed{System: "darwin", Timers: machines.ReadUnsupported, Logs: machines.ReadUnsupported, Files: []machines.FileState{{Path: "/srv/a.log", State: machines.ReadOK}}}, []model.MachineRead{{What: "timers", State: "unsupported"}, {What: "logs", State: "unsupported"}, {What: "file", Path: "/srv/a.log", State: "ok"}}},
	} {
		if got := readsOf(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("%s：%+v，要 %+v", name, got, tc.want)
		}
	}
}
