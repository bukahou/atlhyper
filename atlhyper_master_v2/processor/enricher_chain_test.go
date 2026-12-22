package processor

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

type stepEnricher struct {
	name  string
	calls *[]string
}

func (e stepEnricher) EnrichSnapshot(clusterID string, _ *cluster.ClusterSnapshot) {
	*e.calls = append(*e.calls, e.name+"@"+clusterID)
}

// 几个补快照的按顺序依次补，nil 的跳过
func TestChainEnrichers_InOrderSkipsNil(t *testing.T) {
	var calls []string
	chain := ChainEnrichers(stepEnricher{"workloads", &calls}, nil, stepEnricher{"conformance", &calls})
	chain.EnrichSnapshot("cluster-a", &cluster.ClusterSnapshot{})
	if len(calls) != 2 || calls[0] != "workloads@cluster-a" || calls[1] != "conformance@cluster-a" {
		t.Errorf("顺序 = %v", calls)
	}
}
