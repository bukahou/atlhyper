package admin

import (
	"context"
	"net/http"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
)

type okTester struct{}

func (okTester) TestReceiver(context.Context, int64) error { return nil }

// 通知设置的各个接口：数据填满（枚举取合法值），成功响应与规格逐项一致
func TestNotifyEndpoints_MatchSpec(t *testing.T) {
	svc := newStubNotifyService()
	var policy model.NotifyPolicy
	contract.Fill(&policy)
	policy.MinSeverity = "high"
	svc.policy = &policy
	var smtp model.NotifySMTP
	contract.Fill(&smtp)
	for i := range smtp.AccountMails {
		smtp.AccountMails[i].Kind, smtp.AccountMails[i].Status, smtp.AccountMails[i].ErrorKind = "add_email", "failed", "hourly_limit"
	}
	svc.smtp = &smtp
	var rule model.NotifyRule
	contract.Fill(&rule)
	rule.ID, rule.MinSeverity, rule.Sources = 1, "medium", []string{"incident"}
	for i := range rule.Receivers {
		rule.Receivers[i].Type = "email"
	}
	svc.rules = map[int64]*model.NotifyRule{1: &rule}
	var silence model.NotifySilence
	contract.Fill(&silence)
	silence.ID, silence.State = 1, "active"
	svc.silences = map[int64]*model.NotifySilence{1: &silence}
	var match model.NotifyRuleMatchResult
	contract.Fill(&match)
	for i := range match.Receivers {
		match.Receivers[i].Type = "slack"
	}
	svc.matchResult = &match
	var outline model.NotifyOutline
	contract.Fill(&outline)
	outline.State, outline.LastDelivery.Status = model.NotifyOutlinePartly, "failed"
	for i := range outline.Reaches {
		outline.Reaches[i].Type = "slack"
	}
	for i := range outline.Topics {
		outline.Topics[i].Source = "telemetry"
		for j := range outline.Topics[i].Paths {
			p := &outline.Topics[i].Paths[j]
			p.Severities, p.Outcome = []string{"high"}, model.NotifyPathSends
			for k := range p.Receivers {
				p.Receivers[k].Type, p.Receivers[k].Problem = "email", model.NotifyReceiverNoSMTP
			}
		}
	}
	svc.outline = &outline
	h := NewNotifyHandler(svc, svc)
	h.SetTester(okTester{})

	ruleBody := `{"name":"生产","enabled":true,"clusterIds":[],"sources":["incident"],"minSeverity":"high","receiverIds":[1]}`
	cases := []struct {
		handle           http.HandlerFunc
		method, path, id string
		body             string
		status           int
		target           string
	}{
		{h.GetPolicy, http.MethodGet, "/api/v2/notify/policy", "", "", 200, ""},
		{h.GetOutline, http.MethodGet, "/api/v2/notify/outline", "", "", 200, ""},
		{h.GetSMTP, http.MethodGet, "/api/v2/notify/smtp", "", "", 200, ""},
		{h.ListRules, http.MethodGet, "/api/v2/notify/rules", "", "", 200, ""},
		{h.ListSilences, http.MethodGet, "/api/v2/notify/silences", "", "", 200, ""},
		{h.MatchRule, http.MethodPost, "/api/v2/notify/rules/match", "", `{"source":"incident","severity":"high","clusterId":"c1"}`, 200, ""},
		{h.UpdateRule, http.MethodPut, "/api/v2/notify/rules/{id}", "1", ruleBody, 200, "/api/v2/notify/rules/1"},
		{h.DeleteRule, http.MethodDelete, "/api/v2/notify/rules/{id}", "1", "", 200, "/api/v2/notify/rules/1"},
		{h.ExpireSilence, http.MethodPost, "/api/v2/notify/silences/{id}/expire", "1", "", 200, "/api/v2/notify/silences/1/expire"},
		{h.TestReceiver, http.MethodPost, "/api/v2/notify/receivers/{id}/test", "1", "", 200, "/api/v2/notify/receivers/1/test"},
		{h.DeleteReceiver, http.MethodDelete, "/api/v2/notify/receivers/{id}", "1", "", 200, "/api/v2/notify/receivers/1"},
	}
	for _, c := range cases {
		target := c.target
		if target == "" {
			target = c.path
		}
		rec := notifyCall(c.handle, c.method, target, c.id, c.body)
		if rec.Code != c.status {
			t.Errorf("%s %s：%d %s", c.method, c.path, rec.Code, rec.Body)
			continue
		}
		contract.AssertResponse(t, c.method, c.path, c.status, rec.Body.Bytes())
	}
}
