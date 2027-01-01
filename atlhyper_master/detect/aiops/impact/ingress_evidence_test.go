package impact

import (
	"encoding/json"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 收到的快照里入口那一项怎么写，算不算看过入口：没有请求是看过；没带的（一直省掉空列表的旧版 Station、没查到、没有入口的指标）是不知道
func TestEvidenceFrom_IngressWithoutRequests(t *testing.T) {
	for _, c := range []struct {
		name, body string
		checked    bool
		entries    int
	}{
		{"有请求", `{"sloIngress":[{"serviceKey":"shop/gateway","totalRequests":10,"totalErrors":9,"errorRate":90}]}`, true, 1},
		{"没有请求", `{"sloIngress":[]}`, true, 0},
		{"旧版 Station 省掉了空的一份", `{}`, false, 0},
		{"没查到，也没有上一份", `{"staleSignals":[{"kind":"ingress_slo","unavailable":true}]}`, false, 0},
	} {
		var otel cluster.OTelSnapshot
		if err := json.Unmarshal([]byte(c.body), &otel); err != nil {
			t.Fatal(err)
		}
		ev := EvidenceFrom(&cluster.ClusterSnapshot{OTel: &otel}, nil, false)
		if checked := slices.Contains(ev.Checked(), aiops.ImpactSourceIngressSLO); checked != c.checked || len(ev.Ingress) != c.entries {
			t.Errorf("%s：看过 %v、%d 个入口，要 %v、%d 个", c.name, checked, len(ev.Ingress), c.checked, c.entries)
		}
	}
}
