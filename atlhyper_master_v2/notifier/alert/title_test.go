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
		// 主体键拆成类型与「命名空间/名字」，页面按类型写成话（不显示主体键这种内部写法）；集群级的只有名字
		{Alert{Source: SourceIncident, Labels: map[string]string{LabelSubject: "shop/service/checkout"}}, TitleIncidentRisk, map[string]string{"type": "service", "target": "shop/checkout"}},
		{Alert{Source: SourceIncident, Labels: map[string]string{LabelSubject: "_cluster/node/n1"}}, TitleIncidentRisk, map[string]string{"type": "node", "target": "n1"}},
		{Alert{Source: SourceHeartbeat, ClusterID: "c1"}, TitleAgentOffline, map[string]string{"cluster": "c1"}},
		{Alert{Source: SourceProbe, Details: map[string]string{DetailProbeCheck: ProbeCheckUnreachable, DetailProbeHost: "shop.example.com"}}, TitleProbeUnreachable, map[string]string{"host": "shop.example.com"}},
		{Alert{Source: SourceProbe, Details: map[string]string{DetailProbeCheck: ProbeCheckCertExpiring, DetailProbeHost: "shop.example.com"}}, TitleCertExpiring, map[string]string{"host": "shop.example.com"}},
		// 自带检测（外部探测）开立的事件：按域名写，与原来的探测告警同一个标题
		{Alert{Source: SourceIncident, Labels: map[string]string{LabelSubject: "shop/ingress/web"}, Details: map[string]string{DetailProbeCheck: ProbeCheckUnreachable, DetailProbeHost: "shop.example.com"}}, TitleProbeUnreachable, map[string]string{"host": "shop.example.com"}},
		{Alert{Source: SourceIncident, Labels: map[string]string{LabelSubject: "shop/ingress/web"}, Details: map[string]string{DetailProbeCheck: ProbeCheckCertExpiring, DetailProbeHost: "shop.example.com"}}, TitleCertExpiring, map[string]string{"host": "shop.example.com"}},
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

// 改版前存下的事件标题参数只有主体键：读出时拆成类型与对象，页面同一个模板
func TestUpgradeTitleParams(t *testing.T) {
	got := UpgradeTitleParams(TitleIncidentRisk, map[string]string{"subject": "atlhyper-dev/deployment/plan-sandbox"})
	if got["type"] != "deployment" || got["target"] != "atlhyper-dev/plan-sandbox" {
		t.Errorf("旧参数：%v", got)
	}
	fresh := map[string]string{"type": "pod", "target": "shop/api-1"}
	if got := UpgradeTitleParams(TitleIncidentRisk, fresh); got["type"] != "pod" || got["target"] != "shop/api-1" {
		t.Errorf("新参数原样：%v", got)
	}
	if got := UpgradeTitleParams(TitleProbeUnreachable, map[string]string{"host": "h"}); got["host"] != "h" || len(got) != 1 {
		t.Errorf("别的代码原样：%v", got)
	}
}

// 同一起事件的几份方案各有一条说明：发送记录的标题带上方案改的是什么、改的哪个对象，分得开
func TestNoticeTitleParamsCarryPlan(t *testing.T) {
	base := map[string]string{"type": "deployment", "target": "shop/api"}
	n := Notice{Details: map[string]string{NoticeDetailPlanChange: "scale_replicas", NoticeDetailPlanTarget: "shop/deployment/api"}}
	got := NoticeTitleParams(base, n)
	if got["planChange"] != "scale_replicas" || got["planTarget"] != "shop/api" || got["target"] != "shop/api" {
		t.Errorf("方案的说明：%v", got)
	}
	if _, ok := base["planChange"]; ok {
		t.Error("不改事件告警自己的参数")
	}
	if got := NoticeTitleParams(base, Notice{Details: map[string]string{NoticeDetailActor: "alice"}}); len(got) != len(base) {
		t.Errorf("认领之类不带方案：%v", got)
	}
}
