package machines

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/machine"
)

// 机器上的程序报上来的（machine.Report），这边一样不少地认得；写得不成样子的不收
func TestReport_ReadBack(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	wanted := Collect{Logs: LogsAll, Docker: true, Apps: true, Files: []string{"/var/log/a b.log", "/srv/*.log"}}
	report := machine.Report{Revision: wanted.revision(), Program: "4.1.0-abc1234", Arch: "arm64", Rerun: true, Timers: ReadOK, Logs: ReadDenied, Docker: ReadOK, DockerLogs: "json-file",
		Files: []FileState{{Path: "/var/log/a b.log", State: ReadOK}, {Path: "/srv/*.log", State: ReadMissing}}, Apps: ReadOK, AppsHTTP: 14318, AppsGRPC: 14317, AppsDocker: "172.17.0.1"}
	want := Installed{Revision: report.Revision, At: now, Program: "4.1.0-abc1234", Arch: "arm64", Rerun: true, Timers: ReadOK, Logs: ReadDenied, Docker: ReadOK, DockerLogs: "json-file",
		Files: report.Files, Apps: ReadOK, AppsHTTP: 14318, AppsGRPC: 14317, AppsDocker: "172.17.0.1"}
	if got, err := parseInstalled(report.Encode(), wanted, now); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v\n要 %+v", got, err, want)
	}
	bare := machine.Report{Revision: report.Revision, Program: "4.1.0"} // 刚起来：都还没有问到
	if got, err := parseInstalled(bare.Encode(), wanted, now); err != nil || !reflect.DeepEqual(got, Installed{Revision: report.Revision, At: now, Program: "4.1.0"}) {
		t.Errorf("什么都没有的 %+v %v", got, err)
	}
	for _, program := range []string{"<script>", strings.Repeat("a", 65), "a b"} {
		if _, err := parseInstalled(machine.Report{Revision: report.Revision, Program: program}.Encode(), wanted, now); err == nil {
			t.Errorf("版本写成 %q 也收下了", program)
		}
	}
}

// 改了收什么：我们自己的程序会自己换上，只有它说要多给权限时才要人去跑；早先那种装法的要再跑一次命令
func TestMachine_WhoHasToAct(t *testing.T) {
	collect := Collect{Logs: LogsAll}
	seen := time.Now()
	for name, tc := range map[string]struct {
		in                             *Installed
		seen                           time.Time
		outdated, switching, officials bool
	}{
		"登记了还没装":        {nil, time.Time{}, false, false, false},
		"最早那一版":         {nil, seen, true, false, false},
		"早先的装法":         {&Installed{Revision: collect.revision()}, seen, false, false, true},
		"早先的装法，改过":      {&Installed{Revision: "ab"}, seen, true, false, true},
		"现在的":           {&Installed{Revision: collect.revision(), Program: "4.1.0"}, seen, false, false, false},
		"现在的，刚改过":       {&Installed{Revision: "ab", Program: "4.1.0"}, seen, false, true, false},
		"现在的，要多给权限":     {&Installed{Revision: collect.revision(), Program: "4.1.0", Rerun: true}, seen, true, false, false},
		"现在的，那是上一份要多给的": {&Installed{Revision: "ab", Program: "4.1.0", Rerun: true}, seen, false, true, false},
	} {
		m := Machine{Collect: collect, Installed: tc.in, LastSeenAt: tc.seen}
		if m.Outdated() != tc.outdated || m.Switching() != tc.switching || m.OfficialPrograms() != tc.officials {
			t.Errorf("%s：要人去跑 %v，自己会换 %v，早先的装法 %v", name, m.Outdated(), m.Switching(), m.OfficialPrograms())
		}
	}
}
