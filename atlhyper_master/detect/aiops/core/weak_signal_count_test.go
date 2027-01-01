package core

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 主体的成员里有几条低流量服务的失败信号就记几条（一个服务一条）：两个服务各失败一次的主体不是「只有一个弱信号」
func TestRoundEvidence_CountsWeakSignals(t *testing.T) {
	ev := &roundEvidence{
		lowTraffic: map[string]bool{"shop/service/a": false, "shop/service/b": true, "shop/service/c": false},
		other:      map[string]float64{},
	}
	subjects := map[string]string{"shop/service/a": "shop/deployment/x", "shop/service/b": "shop/deployment/x", "shop/service/c": "shop/deployment/y"}
	risks := map[string]*aiops.SubjectRisk{"shop/deployment/x": {SubjectKey: "shop/deployment/x", RFinal: 0.4}, "shop/deployment/y": {SubjectKey: "shop/deployment/y", RFinal: 0.4}}
	ev.attach(risks, subjects)
	if lt := risks["shop/deployment/x"].LowTrafficBasis(); lt == nil || lt.Signals != 2 || !lt.NewFailure || risks["shop/deployment/x"].OnlyOneWeakSignal() {
		t.Errorf("两个服务各一条：%+v", lt)
	}
	if lt := risks["shop/deployment/y"].LowTrafficBasis(); lt == nil || lt.Signals != 1 || !risks["shop/deployment/y"].OnlyOneWeakSignal() {
		t.Errorf("一个服务一条：%+v", lt)
	}
}
