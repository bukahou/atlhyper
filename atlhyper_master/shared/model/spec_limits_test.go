package model

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"AtlHyper/api/contract"
)

// 规格里写的上限与这里实际校验的同一个数（页面照规格核对它自己先拦的那一份）
func TestSpecLimits_MatchValidation(t *testing.T) {
	doc, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	prop := func(schema, name string) *openapi3.Schema {
		t.Helper()
		s := doc.Components.Schemas[schema]
		if s == nil || s.Value.Properties[name] == nil {
			t.Fatalf("规格里没有 %s.%s", schema, name)
		}
		return s.Value.Properties[name].Value
	}
	bound := func(v *float64) string {
		if v == nil {
			return "没写"
		}
		return fmt.Sprint(int64(*v))
	}
	length := func(v *uint64) string {
		if v == nil {
			return "没写"
		}
		return fmt.Sprint(*v)
	}
	same := func(what, spec string, validated int) {
		t.Helper()
		if spec != fmt.Sprint(validated) {
			t.Errorf("%s：规格写的是 %s，实际校验的是 %d", what, spec, validated)
		}
	}

	for _, r := range []struct {
		schema, name string
		min, max     int
	}{
		{"NotifyUpdateNotifyPolicyRequest", "warningFlapThreshold", minNotifyFlapThreshold, maxNotifyFlapThreshold},
		{"NotifyUpdateNotifyPolicyRequest", "groupWaitSeconds", minNotifyGroupWait, maxNotifyGroupWait},
		{"NotifyUpdateNotifyPolicyRequest", "groupIntervalSeconds", minNotifyGroupInterval, maxNotifyGroupInterval},
		{"NotifyUpdateNotifyPolicyRequest", "repeatIntervalSeconds", minNotifyRepeatInterval, maxNotifyRepeatInterval},
		{"NotifyUpdateNotifyPolicyRequest", "reoccurWindowSeconds", minNotifyReoccur, maxNotifyReoccur},
		{"NotifyUpdateNotifyPolicyRequest", "reoccurSettleSeconds", minNotifyReoccur, maxNotifyReoccur},
		{"NotifyUpdateNotifyPolicyRequest", "reoccurNoticeIntervalSeconds", minNotifyReoccur, maxNotifyReoccur},
		{"NotifyRuleRequest", "groupWaitSeconds", minNotifyGroupWait, maxNotifyGroupWait},
		{"NotifyRuleRequest", "groupIntervalSeconds", minNotifyGroupInterval, maxNotifyGroupInterval},
		{"NotifyRuleRequest", "repeatIntervalSeconds", minNotifyRepeatInterval, maxNotifyRepeatInterval},
	} {
		p := prop(r.schema, r.name)
		same(r.schema+"."+r.name+" 的下限", bound(p.Min), r.min)
		same(r.schema+"."+r.name+" 的上限", bound(p.Max), r.max)
	}

	for _, r := range []struct {
		schema, name string
		max          int
	}{
		{"NotifyCreateNotifySilenceRequest", "comment", maxNotifyCommentRunes},
		{"ClusterRegistration", "clusterId", maxClusterIDLength},
		{"ClusterRegistration", "name", maxClusterNameRunes},
		{"ClusterRegistration", "description", maxClusterDescriptionRunes},
		{"ClusterProfile", "name", maxClusterNameRunes},
		{"ClusterProfile", "description", maxClusterDescriptionRunes},
		{"CreateServiceAccountRequest", "displayName", maxServiceAccountDisplayNameRunes},
		{"IssueAPITokenRequest", "name", maxAPITokenNameRunes},
	} {
		same(r.schema+"."+r.name+" 的长度", length(prop(r.schema, r.name).MaxLength), r.max)
	}

	// 第一个字符另写，所以各减一
	if got, want := prop("CreateServiceAccountRequest", "name").Pattern, fmt.Sprintf("{%d,%d}$", minServiceAccountNameLength-1, maxServiceAccountNameLength-1); !strings.HasSuffix(got, want) {
		t.Errorf("服务账号名：规格写的是 %s，实际校验的长度是 %s", got, want)
	}
	if got, want := prop("NotifyCreateNotifySilenceRequest", "endsAt").Description, fmt.Sprintf("最多 %d 天", maxNotifySilencePeriod/(24*time.Hour)); !strings.Contains(got, want) {
		t.Errorf("静默的时长：规格写的是「%s」，实际校验的是%s", got, want)
	}
}
