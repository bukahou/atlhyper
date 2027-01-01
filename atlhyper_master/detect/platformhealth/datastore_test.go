package platformhealth

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// k3s 默认不用 etcd：同样的判法，页面、原因、证据里一个 etcd 都不出现
func TestDatastore_K3sNeverSaysEtcd(t *testing.T) {
	const row = model.PlatformRowDatastore
	for name, c := range map[string]struct {
		answer       cluster.EndpointCheck
		reason, code string
	}{
		"没答":             {cluster.EndpointCheck{ErrorType: cluster.EndpointErrorBadAnswer}, aiops.PlatformDatastoreFailed, model.PlatformDatastoreFailed},
		"答得慢":            {answeredBefore(cluster.EndpointCheck{OK: true, LatencyMs: 1500}), aiops.PlatformDatastoreSlow, model.PlatformDatastoreSlow},
		"API server 连不上": {answeredBefore(timeout), aiops.PlatformAPIUnreachable, model.PlatformEtcdAPIUnreachable},
		"别的检查没过":         {answeredBefore(cluster.EndpointCheck{ErrorType: cluster.EndpointErrorUnhealthy}), aiops.PlatformAPINotDatastore, model.PlatformDatastoreAPIUnhealthy},
	} {
		l := newLab(t, "node-1", "node-1", "node-2")
		l.kubelet = "v1.33.1+k3s1"
		l.expect(l.step(1))
		l.expectRow(row, model.ToneOK, model.PlatformDatastoreOK)
		l.etcd["node-1"] = c.answer
		l.expect(l.step(2))
		l.expectRow(row, model.ToneWarn, model.PlatformDatastorePending)
		got := l.step(1)
		l.expect(got, fault(node("node-1"), c.reason, high))
		r := l.expectRow(row, model.ToneCrit, c.code)
		if got[0].Metric != aiops.MetricDatastore || strings.Contains(got[0].Detail, "etcd") || strings.Contains(RowText(r, time.UTC), "etcd") {
			t.Errorf("%s：%s，%s，%s", name, got[0].Metric, got[0].Detail, RowText(r, time.UTC))
		}
	}
}

// 数据库出事时节点列表也采不到：照上一次认的叫，正在出的那一处不断开
func TestDatastore_RemembersWithoutNodes(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.kubelet = "v1.33.1+k3s1"
	l.etcd["node-1"] = cluster.EndpointCheck{ErrorType: cluster.EndpointErrorBadAnswer}
	l.step(3)
	snap := l.snapshot()
	snap.Nodes = nil
	if got := l.tracker.Observe("c", snap, nil, l.now); len(got) != 1 || got[0].Metric != aiops.MetricDatastore {
		t.Errorf("%+v", got)
	}
}
