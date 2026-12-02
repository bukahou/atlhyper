package alert

import (
	"slices"
	"testing"

	"AtlHyper/api/contract"
)

func TestTitlePhraseOf(t *testing.T) {
	cases := []struct {
		a      Alert
		code   string
		params map[string]string
	}{
		{Alert{Source: SourceIncident, Labels: map[string]string{LabelSubject: "shop/service/checkout"}}, TitleIncidentRisk, map[string]string{"subject": "shop/service/checkout"}},
		{Alert{Source: SourceHeartbeat, ClusterID: "c1"}, TitleAgentOffline, map[string]string{"cluster": "c1"}},
		{Alert{Source: SourceProbe, Details: map[string]string{DetailProbeCheck: ProbeCheckUnreachable, DetailProbeHost: "shop.example.com"}}, TitleProbeUnreachable, map[string]string{"host": "shop.example.com"}},
		{Alert{Source: SourceProbe, Details: map[string]string{DetailProbeCheck: ProbeCheckCertExpiring, DetailProbeHost: "shop.example.com"}}, TitleCertExpiring, map[string]string{"host": "shop.example.com"}},
		{Alert{Source: SourceK8sEvent, Labels: map[string]string{LabelNamespace: "shop"}, Details: map[string]string{DetailEventKind: "Pod", DetailEventName: "api-1", DetailEventReason: "BackOff"}}, TitleK8sEvent, map[string]string{"kind": "Pod", "resource": "shop/api-1", "reason": "BackOff"}},
		{Alert{Source: SourceK8sEvent, Details: map[string]string{DetailEventKind: "Node", DetailEventName: "n1", DetailEventReason: "NotReady"}}, TitleK8sEvent, map[string]string{"kind": "Node", "resource": "n1", "reason": "NotReady"}},
	}
	for _, c := range cases {
		code, params := TitlePhraseOf(c.a)
		if code != c.code || len(params) != len(c.params) {
			t.Errorf("%s：%q %v", c.a.Source, code, params)
			continue
		}
		for k, v := range c.params {
			if params[k] != v {
				t.Errorf("%s：%s = %q, want %q", c.a.Source, k, params[k], v)
			}
		}
	}
}

// 标题代码与规格里的枚举一一对应
func TestTitleCodes_MatchSpec(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	ref, ok := spec.Components.Schemas["NotifyTitle"]
	if !ok || ref.Value == nil {
		t.Fatal("规格里没有 NotifyTitle")
	}
	var inSpec []string
	for _, v := range ref.Value.Properties["code"].Value.Enum {
		inSpec = append(inSpec, v.(string))
	}
	inCode := slices.Clone(TitleCodes)
	slices.Sort(inSpec)
	slices.Sort(inCode)
	if !slices.Equal(inSpec, inCode) {
		t.Fatalf("规格 %v\n代码 %v", inSpec, inCode)
	}
}
