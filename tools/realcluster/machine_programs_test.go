//go:build realcluster

package realcluster

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// programSecret 真的命令行里会有的那种参数：到哪里都不该看得到
const programSecret = "s3cretPassw0rd"

// whoUses 吃 CPU 的脚本写着脚本的文件名，写盘的写着服务的名字；命令行里别的参数没有送出来。
// 同一台上的 K8s 节点看得到 k3s，Pod 只有合起来的一行
func (m *outsideMachine) whoUses(t *testing.T) {
	if m.id == "" {
		t.Fatal("这台还没有登记：只挑这一步跑时，前面的「登记」与「照页面给的命令装上」也要挑上")
	}
	shell(t, `sudo mkdir -p /opt/shop && printf 'import time\nend = time.time() + 400\nwhile time.time() < end: pass\n' | sudo tee /opt/shop/shop-report.py >/dev/null
		sudo systemd-run --quiet --collect --unit=shop-night --property=Nice=10 sh -c 'python3 /opt/shop/shop-report.py --password `+programSecret+`; true'
		sudo systemd-run --quiet --collect --unit=shop-writer --property=RuntimeMaxSec=400 sh -c 'while :; do dd if=/dev/zero of=/var/tmp/shop-writer bs=1M count=32 conv=fsync 2>/dev/null; sleep 2; done'`)
	t.Cleanup(func() {
		shell(t, `sudo systemctl stop shop-night shop-writer 2>/dev/null; sudo rm -rf /opt/shop /var/tmp/shop-writer; true`)
	})
	has := func(got model.MachinePrograms, resource metrics.ProgramResource, best int, match func(model.ProgramRow) bool) bool {
		for _, list := range got.Lists {
			if list.Resource == resource {
				at := slices.IndexFunc(list.Rows, match)
				return at >= 0 && at < best
			}
		}
		return false
	}
	ask := func(path string, query ...string) (got model.MachinePrograms, text string) {
		var raw json.RawMessage
		if err := m.get(path, &raw, append(query, "start", time.Now().Add(-3*time.Minute).UTC().Format(time.RFC3339), "end", time.Now().UTC().Format(time.RFC3339))...); err != nil {
			return got, err.Error()
		}
		_ = json.Unmarshal(raw, &got)
		return got, string(raw)
	}
	node := strings.TrimSpace(kubectl(t, "get", "nodes", "--output", "jsonpath={.items[0].metadata.name}"))
	cluster := m.detail(t).ClusterID
	var machineText, nodeText string
	for deadline := time.Now().Add(5 * time.Minute); ; time.Sleep(15 * time.Second) {
		var here, there model.MachinePrograms
		here, machineText = ask("/api/v2/machines/" + m.id + "/programs")
		there, nodeText = ask("/api/v2/node-metrics/"+url.PathEscape(node)+"/programs", "cluster_id", cluster)
		for _, text := range []string{machineText, nodeText} {
			if strings.Contains(text, programSecret) {
				t.Fatalf("命令行里的参数送出来了：%.2000s", text)
			}
		}
		k3s := func(r model.ProgramRow) bool { return strings.HasPrefix(r.Name, "k3s") || r.Inside == "k3s" }
		if has(here, metrics.ProgramCPU, 3, func(r model.ProgramRow) bool { return r.Name == "shop-report.py" && r.Inside == "shop-night" }) &&
			has(here, metrics.ProgramWrite, 3, func(r model.ProgramRow) bool { return r.Name == "shop-writer" && r.Kind == "service" }) &&
			has(there, metrics.ProgramMemory, 9, k3s) && has(there, metrics.ProgramCPU, 13, func(r model.ProgramRow) bool { return r.Kind == "pods" }) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("机器：%.3000s\n节点：%.3000s", machineText, nodeText)
		}
	}
}
