//go:build realcluster

package realcluster

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/diskhealth"
)

// disksRead 装好之后读盘的那个小服务自己跑过一次：收紧了的单元起得来，读不到的说得出为什么，认得出是谁的盘的一个字都没有
func (m *outsideMachine) disksRead(t *testing.T) {
	const unit = "atlhyper-machine-disks.service"
	show := func(property string) string { return shell(t, "systemctl show --value --property="+property+" "+unit) }
	eventually(t, 2*time.Minute, func() error {
		if ran := show("ExecMainExitTimestampMonotonic"); ran == "0" || show("ActiveState") != "inactive" {
			return fmt.Errorf("还没有跑完一次：%s、%s", ran, show("ActiveState"))
		}
		return nil
	})
	said := shell(t, "sudo journalctl --no-pager --output=cat --lines=30 --unit="+unit)
	if result := show("Result"); result != "success" {
		t.Fatalf("没有跑成：%s\n%s", result, said)
	}
	for property, want := range map[string]string{"PrivateNetwork": "yes", "DevicePolicy": "closed", "ProtectSystem": "strict", "NoNewPrivileges": "yes",
		"CapabilityBoundingSet": "cap_sys_rawio cap_sys_admin"} {
		if got := show(property); got != want {
			t.Errorf("单元的 %s = %q，应为 %q", property, got, want)
		}
	}
	if next := shell(t, "systemctl show --value --property=NextElapseUSecMonotonic atlhyper-machine-disks.timer"); next == "" || next == "infinity" {
		t.Errorf("下一次没有排上：%q", next)
	}
	written := shell(t, "cat "+diskhealth.OnMachine.Report) // 不用 sudo：平时的 Agent 也是这样读的
	var report diskhealth.Report
	if err := json.Unmarshal([]byte(written), &report); err != nil || len(report.Disks) == 0 {
		t.Fatalf("一块盘都没有写下：%v\n%s", err, written)
	}
	t.Logf("%s\n%s", written, said)
	for _, disk := range report.Disks {
		if (disk.Health == nil) == (disk.Unread == "") || disk.Bytes == 0 {
			t.Errorf("既没有读到，也没有说为什么：%+v", disk)
		}
	}
	for _, secret := range strings.Fields(shell(t, "lsblk --nodeps --noheadings --output SERIAL,WWN")) {
		if len(secret) > 3 && (strings.Contains(written, secret) || strings.Contains(said, secret)) {
			t.Errorf("写下了认得出是谁的盘的：%s", secret)
		}
	}
	if programs := shell(t, "find /etc/systemd/system -maxdepth 1 -name 'atlhyper-machine-disks*' -not -perm 644"); programs != "" {
		t.Errorf("单元的权限不对：%s", programs)
	}
}
