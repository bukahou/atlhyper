package query

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

func namesOf(list []metrics.NodeMetrics) []string {
	out := []string{}
	for _, n := range list {
		out = append(out, n.NodeName)
	}
	return out
}

// 集群里的节点与外面的机器各列各的，哪一边也不混进另一边；机器用登记的名字
func TestMachinesAndNodesAreListedApart(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct{ ids, nodes, machines []string }{
		{[]string{"node-2", machine.HostID("backup-01"), "10.0.0.2", machine.HostID("a")}, []string{"node-2", "node-3"}, []string{"a", "backup-01"}},
		{[]string{"node-2"}, []string{"node-2"}, []string{}},
		{[]string{machine.HostID("node-2")}, []string{}, []string{"node-2"}}, // 名字碰巧与节点一样
	} {
		client := newRecordingCHClient(t, tc.ids...)
		r := &metricsRepository{client: client, nodeRepo: nodeRepoWith(testNode("node-2", "10.0.0.1"), testNode("node-3", "10.0.0.2")), ipMapTTL: time.Minute}
		inCluster, err := r.ListAllNodeMetrics(ctx)
		if err != nil {
			t.Fatal(err)
		}
		outside, err := r.ListMachineMetrics(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(namesOf(inCluster), tc.nodes) || !slices.Equal(namesOf(outside), tc.machines) || outside == nil {
			t.Errorf("%q：节点 %q、机器 %q，要 %q、%q", tc.ids, namesOf(inCluster), namesOf(outside), tc.nodes, tc.machines)
		}
	}
}

// 不按哪一台筛、算整个集群的几条，都把外面的机器排除在外
func TestClusterWideQueries_LeaveMachinesOut(t *testing.T) {
	if !strings.Contains(ClusterNodesOnly, "'"+machine.HostID("")+"'") {
		t.Errorf("条件里不是机器的标识：%s", ClusterNodesOnly)
	}
	if !strings.Contains(nodeMetricsEverQuery, ClusterNodesOnly) {
		t.Errorf("有没有过节点指标：%s", nodeMetricsEverQuery)
	}
}
