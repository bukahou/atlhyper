//go:build realcluster

package realcluster

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/diskhealth"
	"AtlHyper/atlhyper_master/shared/model"
)

// nodeDisksRead 照说明书打开节点的盘的健康：打开之前说得出怎么才有；打开之后读盘的 Pod 起得来，Agent 读得到它写的，
// 一路送到节点接口。测试机的盘是虚拟的，读不到，要说得出为什么
func nodeDisksRead(t *testing.T, c *client) {
	node := kubectl(t, "get", "node", "--output", "jsonpath={.items[0].metadata.name}")
	health := func() (model.HostHealth, error) {
		var got struct {
			Data model.NodeDetailView `json:"data"`
		}
		err := c.get("/api/v2/observe/metrics/nodes/"+node, &got)
		return got.Data.Node.Health, err
	}
	if before, err := health(); err != nil || before.Reader != (model.HealthReader{State: model.HealthReaderSilent, Fix: model.HealthFixEnableChart}) {
		t.Errorf("还没有打开时：%+v %v", before.Reader, err)
	}

	const disksPod = "app.kubernetes.io/component=agent-disks"
	shell(t, "helm upgrade atlhyper ../../deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values --set agent.diskHealth.enabled=true --wait --timeout 5m")
	kubectl(t, "rollout", "status", "--namespace", "atlhyper", "daemonset/atlhyper-agent-disks", "--timeout=3m")
	kubectl(t, "rollout", "status", "--namespace", "atlhyper", "daemonset/atlhyper-agent", "--timeout=3m")

	var seen model.HostHealth
	eventually(t, 6*time.Minute, func() (err error) {
		if seen, err = health(); err == nil && (seen.Reader.State != model.HealthReaderOK || len(seen.Disks) == 0) {
			err = fmt.Errorf("%+v，%d 块盘", seen.Reader, len(seen.Disks))
		}
		return err
	})
	written := shell(t, "sudo cat /var/lib/atlhyper-disks/atlhyper_atlhyper/"+diskhealth.OnNode.Report[strings.LastIndex(diskhealth.OnNode.Report, "/")+1:])
	said := kubectl(t, "logs", "--namespace", "atlhyper", "--selector", disksPod)
	t.Logf("%s\n%s", written, said)
	var report diskhealth.Report
	if err := json.Unmarshal([]byte(written), &report); err != nil || len(report.Disks) != len(seen.Disks) {
		t.Errorf("写下 %d 块盘，接口给了 %d 块：%v", len(report.Disks), len(seen.Disks), err)
	}
	for _, disk := range seen.Disks {
		if (disk.ReadAt == nil) == (disk.Unread == "") || disk.SizeBytes == 0 || !slices.Contains(model.DiskUnreads(), disk.Unread) {
			t.Errorf("既没有读到，也没有说为什么：%+v", disk)
		}
	}
	for _, secret := range strings.Fields(shell(t, "lsblk --nodeps --noheadings --output SERIAL,WWN")) {
		if len(secret) > 3 && (strings.Contains(written, secret) || strings.Contains(said, secret)) {
			t.Errorf("写下了认得出是谁的盘的：%s", secret)
		}
	}
	if restarts := kubectl(t, "get", "pod", "--namespace", "atlhyper", "--selector", disksPod, "--output", "jsonpath={.items[*].status.containerStatuses[*].restartCount}"); restarts != "0" {
		t.Errorf("读盘的重启过：%s", restarts)
	}
	for _, i := range c.incidents(t) {
		if strings.Contains(i.Name, node) {
			t.Errorf("误报：%+v", i)
		}
	}
}
