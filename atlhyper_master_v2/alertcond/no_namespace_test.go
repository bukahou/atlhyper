package alertcond

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 不报命名空间的服务以前记成 default：盯着「default/它」建的条件，换成空命名空间之后照样读得到（实体键用新的占位）
func TestReadings_LegacyDefaultNamespaceTarget(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
		{Name: "batch-job", Namespace: "", RPS: 1, SuccessRate: 0.9},
	}}}
	rs := readings(snap, model.ConditionTarget{Kind: "service", Namespace: "default", Name: "batch-job"}, "service.error_rate")
	if len(rs) != 1 || rs[0].entityKey != "_none/service/batch-job" {
		t.Errorf("旧条件照样读得到：%+v", rs)
	}
	if rs := readings(snap, model.ConditionTarget{Kind: "service", Namespace: "", Name: "batch-job"}, "service.error_rate"); len(rs) != 1 {
		t.Errorf("新条件：%+v", rs)
	}
}
