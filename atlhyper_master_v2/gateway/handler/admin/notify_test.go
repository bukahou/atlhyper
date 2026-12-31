package admin

import (
	"AtlHyper/api/contract"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier"
	"AtlHyper/atlhyper_master_v2/notifier/channel"
)

// 占位凭据：不是任何真实系统的地址或密码
const (
	handlerTestWebhook  = "https://hooks.example.com/services/T000/B000/placeholder-not-real"
	handlerTestPassword = "placeholder-not-a-real-password"
)

// stubNotifyService 同时充当读与写两侧的替身，记录收到的参数
type stubNotifyService struct {
	policy            *model.NotifyPolicy
	alerts            []model.NotifyAlert
	deliveries        []model.NotifyDelivery
	deliveryMessage   *model.NotifyDeliveryMessage
	deliveryMessageID int64
	receivers         map[int64]*model.NotifyReceiver
	rules             map[int64]*model.NotifyRule
	silences          map[int64]*model.NotifySilence
	// matchResult 试匹配的结果；不给时返回空结果
	matchResult *model.NotifyRuleMatchResult

	deliveryQuery model.NotifyDeliveryQuery
	silenceState  string

	receiverRequest *model.NotifyReceiverRequest
	policyRequest   *model.UpdateNotifyPolicyRequest
	smtp            *model.NotifySMTP
	smtpRequest     *model.UpdateNotifySMTPRequest
	reorderedIDs    []int64
	silenceCreator  string
	expiredID       int64
	updatedID       int64
	deletedID       int64

	opsErr error // 写操作统一返回的错误

	outline *model.NotifyOutline
}

func (s *stubNotifyService) GetNotifyPolicy(context.Context) (*model.NotifyPolicy, error) {
	return s.policy, nil
}
func (s *stubNotifyService) GetNotifyOutline(context.Context) (*model.NotifyOutline, error) {
	return s.outline, nil
}
func (s *stubNotifyService) GetNotifySMTP(context.Context) (*model.NotifySMTP, error) {
	if s.smtp == nil {
		return &model.NotifySMTP{AccountMails: []model.AccountMail{}}, nil
	}
	return s.smtp, nil
}
func (s *stubNotifyService) UpdateNotifySMTP(_ context.Context, _ model.Operator, req *model.UpdateNotifySMTPRequest) error {
	if s.opsErr != nil {
		return s.opsErr
	}
	s.smtpRequest = req
	updatedAt := "2026-11-15T10:00:00Z"
	s.smtp = &model.NotifySMTP{Configured: true, Host: req.Host, Port: req.Port, User: req.User, TLS: req.TLS,
		FromAddress: req.FromAddress, PasswordConfigured: true, UpdatedAt: &updatedAt, AccountMails: []model.AccountMail{}}
	return nil
}
func (s *stubNotifyService) GetNotifyDeliveryMessage(_ context.Context, id int64) (*model.NotifyDeliveryMessage, error) {
	s.deliveryMessageID = id
	return s.deliveryMessage, nil
}
func (s *stubNotifyService) ListNotifyDeliveries(_ context.Context, opts model.NotifyDeliveryQuery) ([]model.NotifyDelivery, int, error) {
	s.deliveryQuery = opts
	return s.deliveries, len(s.deliveries), nil
}
func (s *stubNotifyService) ListNotifyReceivers(context.Context) ([]model.NotifyReceiver, error) {
	var list []model.NotifyReceiver
	for _, receiver := range s.receivers {
		list = append(list, *receiver)
	}
	return list, nil
}
func (s *stubNotifyService) GetNotifyReceiver(_ context.Context, id int64) (*model.NotifyReceiver, error) {
	return s.receivers[id], nil
}
func (s *stubNotifyService) ListNotifyRules(context.Context) ([]model.NotifyRule, error) {
	var list []model.NotifyRule
	for _, rule := range s.rules {
		list = append(list, *rule)
	}
	return list, nil
}
func (s *stubNotifyService) GetNotifyRule(_ context.Context, id int64) (*model.NotifyRule, error) {
	return s.rules[id], nil
}
func (s *stubNotifyService) ListNotifySilences(_ context.Context, state string) ([]model.NotifySilence, error) {
	s.silenceState = state
	var list []model.NotifySilence
	for _, silence := range s.silences {
		list = append(list, *silence)
	}
	return list, nil
}
func (s *stubNotifyService) GetNotifySilence(_ context.Context, id int64) (*model.NotifySilence, error) {
	return s.silences[id], nil
}
func (s *stubNotifyService) MatchNotifyRule(_ context.Context, req *model.NotifyRuleMatchRequest) (*model.NotifyRuleMatchResult, error) {
	if err := model.ValidateNotifyRuleMatch(req); err != nil {
		return nil, err
	}
	if s.matchResult != nil {
		return s.matchResult, nil
	}
	return &model.NotifyRuleMatchResult{Receivers: []model.NotifyReceiverRef{}}, nil
}

func (s *stubNotifyService) UpdateNotifyPolicy(_ context.Context, req *model.UpdateNotifyPolicyRequest) error {
	s.policyRequest = req
	return s.opsErr
}
func (s *stubNotifyService) CreateNotifyReceiver(_ context.Context, req *model.NotifyReceiverRequest) (int64, error) {
	s.receiverRequest = req
	return 1, s.opsErr
}
func (s *stubNotifyService) UpdateNotifyReceiver(_ context.Context, id int64, req *model.NotifyReceiverRequest) error {
	s.updatedID, s.receiverRequest = id, req
	return s.opsErr
}
func (s *stubNotifyService) DeleteNotifyReceiver(_ context.Context, id int64) error {
	s.deletedID = id
	return s.opsErr
}
func (s *stubNotifyService) CreateNotifyRule(context.Context, *model.NotifyRuleRequest) (int64, error) {
	return 1, s.opsErr
}
func (s *stubNotifyService) UpdateNotifyRule(_ context.Context, id int64, _ *model.NotifyRuleRequest) error {
	s.updatedID = id
	return s.opsErr
}
func (s *stubNotifyService) DeleteNotifyRule(_ context.Context, id int64) error {
	s.deletedID = id
	return s.opsErr
}
func (s *stubNotifyService) ReorderNotifyRules(_ context.Context, ids []int64) error {
	s.reorderedIDs = ids
	return s.opsErr
}
func (s *stubNotifyService) CreateNotifySilence(_ context.Context, _ *model.CreateNotifySilenceRequest, createdBy string) (int64, error) {
	s.silenceCreator = createdBy
	return 1, s.opsErr
}
func (s *stubNotifyService) ExpireNotifySilence(_ context.Context, id int64) error {
	s.expiredID = id
	return s.opsErr
}

func newStubNotifyService() *stubNotifyService {
	return &stubNotifyService{
		policy: &model.NotifyPolicy{IncidentAlertsEnabled: true, MinSeverity: "low", DefaultReceiverIDs: []int64{}},
		receivers: map[int64]*model.NotifyReceiver{
			1: {ID: 1, Name: "值班频道", Type: "slack", Enabled: true, Slack: &model.NotifySlackConfig{WebhookConfigured: true}},
		},
		rules:    map[int64]*model.NotifyRule{1: {ID: 1, Name: "生产高严重度", Position: 1, ClusterIDs: []string{}, Sources: []string{}, ReceiverIDs: []int64{}}},
		silences: map[int64]*model.NotifySilence{1: {ID: 1, Comment: "数据库升级", State: "active"}},
	}
}

// fakeReceiverTester 测试发送的替身
type fakeReceiverTester struct {
	err    error
	gotID  int64
	called bool
}

func (f *fakeReceiverTester) TestReceiver(_ context.Context, id int64) error {
	f.called, f.gotID = true, id
	return f.err
}

// notifyCall 直接调用一个 handler 方法；pathID 非空时作为路径参数 {id}
func notifyCall(handle http.HandlerFunc, method, target, pathID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if pathID != "" {
		req.SetPathValue("id", pathID)
	}
	rec := httptest.NewRecorder()
	handle(rec, req)
	return rec
}

func notifyBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON：%s", rec.Body.String())
	}
	return body
}

// ==================== 列表：空时是 [] 与 0，查询参数原样传到 service ====================

func TestNotifyLists_EmptyIsArrayNotNull(t *testing.T) {
	svc := newStubNotifyService()
	svc.receivers, svc.rules, svc.silences = nil, nil, nil
	h := NewNotifyHandler(svc, svc)

	for name, handle := range map[string]http.HandlerFunc{
		"deliveries": h.ListDeliveries, "receivers": h.ListReceivers, "rules": h.ListRules, "silences": h.ListSilences,
	} {
		rec := notifyCall(handle, http.MethodGet, "/api/v2/notify/"+name, "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", name, rec.Code, rec.Body.String())
		}
		body := notifyBody(t, rec)
		data, isArray := body["data"].([]any)
		if !isArray || len(data) != 0 {
			t.Errorf("%s：空列表的 data 应是 []，实际 %s", name, rec.Body.String())
		}
		if total, isNumber := body["total"].(float64); !isNumber || total != 0 {
			t.Errorf("%s：total 应是数字 0，实际 %v", name, body["total"])
		}
	}
}

func TestNotifyLists_QueryParams(t *testing.T) {
	svc := newStubNotifyService()
	h := NewNotifyHandler(svc, svc)

	notifyCall(h.ListDeliveries, http.MethodGet, "/api/v2/notify/deliveries?fingerprint=incident:inc-1&status=failed&limit=9999", "", "")
	if svc.deliveryQuery.Fingerprint != "incident:inc-1" || svc.deliveryQuery.Status != "failed" || svc.deliveryQuery.Limit != maxNotifyPageSize {
		t.Errorf("送达记录查询条件不对（limit 有上限）: %+v", svc.deliveryQuery)
	}
	notifyCall(h.ListSilences, http.MethodGet, "/api/v2/notify/silences?state=expired", "", "")
	if svc.silenceState != "expired" {
		t.Errorf("静默状态没有传到 service: %q", svc.silenceState)
	}

	for _, bad := range []struct {
		handle http.HandlerFunc
		target string
	}{
		{h.ListDeliveries, "/api/v2/notify/deliveries?status=sent"},
		{h.ListSilences, "/api/v2/notify/silences?state=done"},
	} {
		if rec := notifyCall(bad.handle, http.MethodGet, bad.target, "", ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d，期望 400", bad.target, rec.Code)
		}
	}
}

// ==================== 策略 ====================

func TestNotifyPolicy_GetAndUpdate(t *testing.T) {
	svc := newStubNotifyService()
	h := NewNotifyHandler(svc, svc)

	rec := notifyCall(h.GetPolicy, http.MethodGet, "/api/v2/notify/policy", "", "")
	if rec.Code != http.StatusOK || notifyBody(t, rec)["data"].(map[string]any)["minSeverity"] != "low" {
		t.Errorf("读取策略不对: %d %s", rec.Code, rec.Body.String())
	}

	rec = notifyCall(h.UpdatePolicy, http.MethodPut, "/api/v2/notify/policy", "", `{"incidentAlertsEnabled":false,"minSeverity":"high"}`)
	if rec.Code != http.StatusOK || svc.policyRequest == nil || *svc.policyRequest.IncidentAlertsEnabled || *svc.policyRequest.MinSeverity != "high" {
		t.Errorf("保存策略不对: %d %+v", rec.Code, svc.policyRequest)
	}
	if body := notifyBody(t, rec); body["message"] != "已保存" || body["data"] == nil {
		t.Errorf("保存后应带回当前策略: %s", rec.Body.String())
	}

	svc.opsErr = errors.Join(model.ErrInvalidNotifyInput, errors.New("groupWaitSeconds 须在 0–600 之间"))
	if rec := notifyCall(h.UpdatePolicy, http.MethodPut, "/api/v2/notify/policy", "", `{}`); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "groupWaitSeconds") {
		t.Errorf("校验错误应是 400 并带出原因: %d %s", rec.Code, rec.Body.String())
	}
	if rec := notifyCall(h.UpdatePolicy, http.MethodPut, "/api/v2/notify/policy", "", `not json`); rec.Code != http.StatusBadRequest {
		t.Errorf("请求体不是 JSON 应是 400，实际 %d", rec.Code)
	}
}

// ==================== 发件设置 ====================

func TestNotifySMTP_GetAndUpdate(t *testing.T) {
	svc := newStubNotifyService()
	h := NewNotifyHandler(svc, svc)

	rec := notifyCall(h.GetSMTP, http.MethodGet, "/api/v2/notify/smtp", "", "")
	data, _ := notifyBody(t, rec)["data"].(map[string]any)
	if rec.Code != http.StatusOK || data == nil || data["configured"] != false || data["updatedAt"] != nil {
		t.Errorf("从没保存过应返回未配置、updatedAt 为 null: %d %s", rec.Code, rec.Body.String())
	}

	const password = "placeholder-not-a-real-password"
	rec = notifyCall(h.UpdateSMTP, http.MethodPut, "/api/v2/notify/smtp", "",
		`{"host":"smtp.example.com","port":587,"user":"ops@example.com","password":"`+password+`","tls":true,"fromAddress":""}`)
	if rec.Code != http.StatusOK || svc.smtpRequest == nil || svc.smtpRequest.Password != password || svc.smtpRequest.Port != 587 {
		t.Fatalf("保存发件设置不对: %d %+v", rec.Code, rec.Body.String())
	}
	body := notifyBody(t, rec)
	if body["message"] != "已保存" || body["data"].(map[string]any)["configured"] != true {
		t.Errorf("保存后应带回当前设置: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), password) {
		t.Errorf("响应里不能有密码: %s", rec.Body.String())
	}

	svc.opsErr = errors.Join(model.ErrInvalidNotifyInput, errors.New("第一次保存发件设置必须填写 SMTP 密码"))
	if rec := notifyCall(h.UpdateSMTP, http.MethodPut, "/api/v2/notify/smtp", "", `{}`); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "SMTP 密码") {
		t.Errorf("校验错误应是 400 并带出原因: %d %s", rec.Code, rec.Body.String())
	}
	svc.opsErr = &model.ReauthRequired{Method: model.ReauthPassword}
	if rec := notifyCall(h.UpdateSMTP, http.MethodPut, "/api/v2/notify/smtp", "", `{}`); rec.Code != http.StatusForbidden || notifyBody(t, rec)["code"] != "reauth_required" {
		t.Errorf("要先确认是本人应是 403，写着怎么确认: %d %s", rec.Code, rec.Body.String())
	}
	if rec := notifyCall(h.UpdateSMTP, http.MethodPut, "/api/v2/notify/smtp", "", `not json`); rec.Code != http.StatusBadRequest {
		t.Errorf("请求体不是 JSON 应是 400，实际 %d", rec.Code)
	}
}

// 由部署配置给的改不了：409，写明为什么；请求体不对的照旧先说请求体
func TestNotifySMTP_DeployedIsRefused(t *testing.T) {
	svc := newStubNotifyService()
	h := NewNotifyHandler(svc, svc)
	svc.opsErr = database.ErrNotifySMTPDeployed
	rec := notifyCall(h.UpdateSMTP, http.MethodPut, "/api/v2/notify/smtp", "", `{"host":"smtp.example.com","port":587,"user":"placeholder-smtp-user","password":"placeholder-smtp-password","tls":true,"fromAddress":""}`)
	if rec.Code != http.StatusConflict || notifyBody(t, rec)["code"] != "mail_server_deployed" || !strings.Contains(rec.Body.String(), "MASTER_SMTP_") {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "placeholder") {
		t.Errorf("把填的写进了响应：%s", rec.Body.String())
	}
	contract.AssertResponse(t, http.MethodPut, "/api/v2/notify/smtp", http.StatusConflict, rec.Body.Bytes())
}

// ==================== 接收人 ====================

func TestCreateReceiver(t *testing.T) {
	svc := newStubNotifyService()
	h := NewNotifyHandler(svc, svc)
	body := `{"name":"值班频道","type":"slack","enabled":true,"slack":{"webhookUrl":"` + handlerTestWebhook + `"}}`

	rec := notifyCall(h.CreateReceiver, http.MethodPost, "/api/v2/notify/receivers", "", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("新建应返回 201，实际 %d %s", rec.Code, rec.Body.String())
	}
	if svc.receiverRequest == nil || svc.receiverRequest.Slack.WebhookURL != handlerTestWebhook {
		t.Errorf("凭据应传到 service: %+v", svc.receiverRequest)
	}
	// 响应里是脱敏后的接收人：只有「是否已配置」
	if strings.Contains(rec.Body.String(), "hooks.example.com") || !strings.Contains(rec.Body.String(), `"webhookConfigured":true`) {
		t.Errorf("响应不应带 Webhook 地址: %s", rec.Body.String())
	}

	cases := []struct {
		err      error
		wantCode int
		wantText string
	}{
		{database.ErrNotifyReceiverNameTaken, http.StatusConflict, "名称"},
		{errors.Join(model.ErrInvalidNotifyInput, errors.New("Webhook 地址必须以 https:// 开头")), http.StatusBadRequest, "https"},
		{database.ErrNotifyEncryptionUnavailable, http.StatusInternalServerError, ""},
		{errors.New("disk full: " + handlerTestWebhook), http.StatusInternalServerError, ""},
	}
	for _, c := range cases {
		svc.opsErr = c.err
		rec := notifyCall(h.CreateReceiver, http.MethodPost, "/api/v2/notify/receivers", "", body)
		if rec.Code != c.wantCode || !strings.Contains(rec.Body.String(), c.wantText) {
			t.Errorf("%v → %d %s，期望 %d 且含 %q", c.err, rec.Code, rec.Body.String(), c.wantCode, c.wantText)
		}
		// 任何错误响应都不回显请求里的凭据，内部错误的细节也不外露
		if strings.Contains(rec.Body.String(), "placeholder-not-real") || strings.Contains(rec.Body.String(), "disk full") {
			t.Errorf("错误响应泄漏了内容: %s", rec.Body.String())
		}
	}
}

func TestUpdateAndDeleteReceiver(t *testing.T) {
	svc := newStubNotifyService()
	h := NewNotifyHandler(svc, svc)

	// 启停：其余字段原样带上、凭据传空串
	rec := notifyCall(h.UpdateReceiver, http.MethodPut, "/api/v2/notify/receivers/1", "1",
		`{"name":"值班频道","type":"slack","enabled":false,"slack":{"webhookUrl":""}}`)
	if rec.Code != http.StatusOK || svc.updatedID != 1 || svc.receiverRequest.Enabled == nil || *svc.receiverRequest.Enabled {
		t.Errorf("修改接收人不对: %d %+v", rec.Code, svc.receiverRequest)
	}

	for _, badID := range []string{"abc", "0", "-3", ""} {
		if rec := notifyCall(h.UpdateReceiver, http.MethodPut, "/api/v2/notify/receivers/x", badID, `{}`); rec.Code != http.StatusBadRequest {
			t.Errorf("id=%q 应是 400，实际 %d", badID, rec.Code)
		}
	}

	svc.opsErr = database.ErrNotifyReceiverNotFound
	if rec := notifyCall(h.UpdateReceiver, http.MethodPut, "/api/v2/notify/receivers/9", "9", `{"name":"x","type":"slack"}`); rec.Code != http.StatusNotFound {
		t.Errorf("不存在的接收人应是 404，实际 %d", rec.Code)
	}

	// 删除：仍被引用 → 409，文字里写明被谁引用
	svc.opsErr = &model.NotifyReceiverInUseError{Rules: []string{"生产高严重度"}, DefaultPolicy: true}
	rec = notifyCall(h.DeleteReceiver, http.MethodDelete, "/api/v2/notify/receivers/1", "1", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "生产高严重度") || !strings.Contains(rec.Body.String(), "默认策略") {
		t.Errorf("被引用时应是 409 并写明被谁引用: %d %s", rec.Code, rec.Body.String())
	}
	// 页面按代码与参数写成各自的语言，不读那段文字
	if body := rec.Body.String(); !strings.Contains(body, `"problem":"receiver_in_use"`) || !strings.Contains(body, `"rules":["生产高严重度"]`) || !strings.Contains(body, `"defaultPolicy":true`) {
		t.Errorf("被引用的原因代码与参数: %s", body)
	}
	svc.opsErr = model.NewInputProblem(model.ErrInvalidNotifyInput, "port", model.ProblemOutOfRange, map[string]any{"min": 1, "max": 65535}, "SMTP 端口须在 1–65535 之间")
	if rec := notifyCall(h.UpdateReceiver, http.MethodPut, "/api/v2/notify/receivers/9", "9", `{"name":"x","type":"slack"}`); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), `"field":"port","problem":"out_of_range","params":{"max":65535,"min":1}`) {
		t.Errorf("哪一项不合格: %d %s", rec.Code, rec.Body.String())
	}
	svc.opsErr = nil
	if rec := notifyCall(h.DeleteReceiver, http.MethodDelete, "/api/v2/notify/receivers/1", "1", ""); rec.Code != http.StatusOK || svc.deletedID != 1 {
		t.Errorf("删除应成功: %d", rec.Code)
	}
}

func TestTestReceiver(t *testing.T) {
	svc := newStubNotifyService()
	h := NewNotifyHandler(svc, svc)

	if rec := notifyCall(h.TestReceiver, http.MethodPost, "/api/v2/notify/receivers/1/test", "1", ""); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("通知模块没接上时应是 503，实际 %d", rec.Code)
	}

	cases := []struct {
		name     string
		err      error
		wantCode int
		wantText string
	}{
		{"成功", nil, http.StatusOK, "测试消息已发送"},
		{"接收人不存在", notifier.ErrReceiverNotFound, http.StatusNotFound, "不存在"},
		{"配置不完整", notifier.ErrReceiverConfigIncomplete, http.StatusBadRequest, "不完整"},
		{"未配置发件设置：说明缺的是什么", channel.ErrSMTPNotConfigured, http.StatusBadRequest, `"problem":"smtp_missing"`},
		{"发送失败：502 带原因", errors.New("Slack HTTP 404: no_service"), http.StatusBadGateway, "no_service"},
	}
	for _, c := range cases {
		tester := &fakeReceiverTester{err: c.err}
		h.SetTester(tester)
		rec := notifyCall(h.TestReceiver, http.MethodPost, "/api/v2/notify/receivers/7/test", "7", "")
		if rec.Code != c.wantCode || !strings.Contains(rec.Body.String(), c.wantText) || !tester.called || tester.gotID != 7 {
			t.Errorf("%s：%d %s（期望 %d 且含 %q）", c.name, rec.Code, rec.Body.String(), c.wantCode, c.wantText)
		}
	}
}

// ==================== 路由规则 ====================

func TestRuleEndpoints(t *testing.T) {
	svc := newStubNotifyService()
	h := NewNotifyHandler(svc, svc)

	if rec := notifyCall(h.CreateRule, http.MethodPost, "/api/v2/notify/rules", "", `{"name":"生产高严重度","minSeverity":"high","receiverIds":[]}`); rec.Code != http.StatusCreated {
		t.Errorf("新建规则应返回 201，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec := notifyCall(h.UpdateRule, http.MethodPut, "/api/v2/notify/rules/1", "1", `{"name":"改名"}`); rec.Code != http.StatusOK || svc.updatedID != 1 {
		t.Errorf("修改规则不对: %d", rec.Code)
	}
	if rec := notifyCall(h.ReorderRules, http.MethodPut, "/api/v2/notify/rules/order", "", `{"ids":[3,1,2]}`); rec.Code != http.StatusOK ||
		len(svc.reorderedIDs) != 3 || svc.reorderedIDs[0] != 3 {
		t.Errorf("重排不对: %d %v", rec.Code, svc.reorderedIDs)
	}
	if rec := notifyCall(h.MatchRule, http.MethodPost, "/api/v2/notify/rules/match", "", `{"clusterId":"prod","source":"incident","severity":"high"}`); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"matchedRule":null`) || !strings.Contains(rec.Body.String(), `"receivers":[]`) {
		t.Errorf("试匹配不对: %d %s", rec.Code, rec.Body.String())
	}
	if rec := notifyCall(h.MatchRule, http.MethodPost, "/api/v2/notify/rules/match", "", `{"clusterId":"prod","source":"incident","severity":"urgent"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("试匹配的严重度不合法应是 400，实际 %d", rec.Code)
	}

	svc.opsErr = database.ErrNotifyRuleOrderMismatch
	if rec := notifyCall(h.ReorderRules, http.MethodPut, "/api/v2/notify/rules/order", "", `{"ids":[1]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("不是全部规则的排列应是 400，实际 %d", rec.Code)
	}
	svc.opsErr = database.ErrNotifyRuleNotFound
	if rec := notifyCall(h.DeleteRule, http.MethodDelete, "/api/v2/notify/rules/9", "9", ""); rec.Code != http.StatusNotFound {
		t.Errorf("不存在的规则应是 404，实际 %d", rec.Code)
	}
}

// ==================== 静默 ====================

func TestSilenceEndpoints(t *testing.T) {
	svc := newStubNotifyService()
	h := NewNotifyHandler(svc, svc)

	// 创建人取自当前登录的主体，不信任请求体
	req := httptest.NewRequest(http.MethodPost, "/api/v2/notify/silences",
		strings.NewReader(`{"clusterId":"prod","endsAt":"2026-11-15T12:00:00Z","comment":"数据库升级","createdBy":"someone-else"}`))
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 3, Name: "operator", Level: middleware.RoleOperator}))
	rec := httptest.NewRecorder()
	h.CreateSilence(rec, req)
	if rec.Code != http.StatusCreated || svc.silenceCreator != "operator" {
		t.Errorf("新建静默不对: %d 创建人=%q", rec.Code, svc.silenceCreator)
	}

	if rec := notifyCall(h.ExpireSilence, http.MethodPost, "/api/v2/notify/silences/1/expire", "1", ""); rec.Code != http.StatusOK || svc.expiredID != 1 {
		t.Errorf("提前结束不对: %d", rec.Code)
	}
	svc.opsErr = database.ErrNotifySilenceNotFound
	if rec := notifyCall(h.ExpireSilence, http.MethodPost, "/api/v2/notify/silences/9/expire", "9", ""); rec.Code != http.StatusNotFound {
		t.Errorf("不存在的静默应是 404，实际 %d", rec.Code)
	}
}

// 请求体有大小上限：不让一个请求占住大量内存
func TestNotifyBodyTooLarge(t *testing.T) {
	svc := newStubNotifyService()
	h := NewNotifyHandler(svc, svc)
	huge := `{"name":"` + strings.Repeat("x", maxNotifyBodyBytes) + `"}`
	if rec := notifyCall(h.CreateRule, http.MethodPost, "/api/v2/notify/rules", "", huge); rec.Code != http.StatusBadRequest {
		t.Errorf("超大的请求体应被拒绝，实际 %d", rec.Code)
	}
}

// deliveredWhat 每一样都有值的「出了什么事」（真的一条里不会样样都有）
func deliveredWhat() *aiops.IncidentWhat {
	at, value := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), 4.6
	return &aiops.IncidentWhat{Kind: aiops.WhatFailing, Signal: aiops.SignalAPMErrors, At: at, Services: []string{"checkout"},
		Number:    &aiops.WhatNumber{Unit: aiops.UsualPercent, Now: &value, Usual: &value, Bound: aiops.UsualMost, Since: &at},
		Operation: &aiops.WorseOperation{Name: "POST /pay", Now: value, Usual: &value, Seldom: 3},
		Replicas:  &aiops.WhatReplicas{Desired: 2, Down: 1},
		Behind:    &aiops.WhatObject{Type: "service", Namespace: "shop", Name: "pay"},
		Memory:    &aiops.WhatMemory{Container: "app", Limit: "512Mi", NowBytes: 1, LimitBytes: 2, FullFrom: &at},
		Script:    &aiops.ScriptTrouble{Machine: "report-vm", Script: "backup", Since: at, LastAt: at, ExitCode: new(int), Seconds: new(int64), UsualSeconds: new(int64), Failures: 1, Runs: 3, EverySeconds: 60, Over: aiops.ItemOverGone},
		Disk:      &aiops.DiskTrouble{Host: "backup-01", Outside: true, Mount: "/data", Role: "data", TotalBytes: 100, LeftBytes: 3, LeftPct: 3, Days: new(float64), Over: aiops.ItemOverGone},
		Hardware:  &aiops.HardwareTrouble{Host: "node-1", Over: aiops.ItemOverGone, Findings: []aiops.HardwareFact{{Part: "disk", Name: "sda", Model: "EXAMPLE HDD", Code: "failing", Tone: "crit", Value: &value, From: &value}}},
		Middleware: &aiops.MiddlewareTrouble{ID: "redis/shop/cache", Kind: "redis", Namespace: "shop", Name: "cache", Label: "Redis shop/cache", Over: aiops.ItemOverGone,
			Findings: []aiops.MiddlewareFact{{Code: "memory_full", Tone: "warn", Pod: "cache-0", Instances: 2, Value: &value, Limit: &value, Pct: &value, Seconds: new(int64)}}},
		Container: &aiops.ContainerTrouble{Machine: "shop-docker", Container: "shop-worker", Image: "shop/worker:2", Since: at, RanFor: 60, Over: aiops.ItemOverGone},
		Machines:  &aiops.SilentMachines{Names: []string{"build-box"}, Count: 1, Since: at, LastSeenAt: at, DiskPct: &value},
		Condition: &aiops.WhatCondition{Name: "Checkout errors", Value: value, Threshold: 3, Op: "gt", Unit: "%"}}
}

// 发送记录：失败的带类别与事件编号，没失败的为空串；响应与规格一致
func TestListDeliveries_MatchesSpec(t *testing.T) {
	svc := newStubNotifyService()
	svc.deliveries = []model.NotifyDelivery{
		{ID: 1, BatchID: "b1", Fingerprint: "incident:inc-1", AlertTitle: "t", ReceiverID: 2, ReceiverName: "ops", ReceiverType: "slack",
			Title: &model.NotifyTitle{Code: "incident_risk", Params: map[string]string{"subject": "shop/service/checkout"}},
			What:  deliveredWhat(),
			Kind:  "firing", Status: "failed", Attempts: 2, LastError: "Slack 返回状态码 403", ErrorKind: "rejected", IncidentID: "inc-1",
			CreatedAt: "2026-12-02T10:00:00Z", UpdatedAt: "2026-12-02T10:01:00Z"},
		{ID: 2, BatchID: "b2", Fingerprint: "notice:7", AlertTitle: "t", Kind: "owner_claimed", Status: "success",
			CreatedAt: "2026-12-02T10:00:00Z", UpdatedAt: "2026-12-02T10:00:00Z"},
	}
	h := NewNotifyHandler(svc, svc)
	rec := notifyCall(h.ListDeliveries, http.MethodGet, "/api/v2/notify/deliveries", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/notify/deliveries", http.StatusOK, rec.Body.Bytes())
}

// 接收人列表：有发过的带「最近一次」，没发过的为 null；响应与规格一致
func TestListReceivers_MatchesSpec(t *testing.T) {
	svc := newStubNotifyService()
	svc.receivers = map[int64]*model.NotifyReceiver{
		1: {ID: 1, Name: "ops", Type: "slack", Enabled: true, Slack: &model.NotifySlackConfig{WebhookConfigured: true},
			CreatedAt: "2026-12-01T00:00:00Z", UpdatedAt: "2026-12-01T00:00:00Z",
			LastDelivery: &model.NotifyReceiverLastDelivery{At: "2026-12-02T10:00:00Z", Status: "failed", ErrorKind: "timeout"}},
		2: {ID: 2, Name: "mail", Type: "email", Enabled: false, Email: &model.NotifyEmailConfig{ToAddresses: []string{"ops@example.com"}},
			CreatedAt: "2026-12-01T00:00:00Z", UpdatedAt: "2026-12-01T00:00:00Z"},
	}
	h := NewNotifyHandler(svc, svc)
	rec := notifyCall(h.ListReceivers, http.MethodGet, "/api/v2/notify/receivers", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/notify/receivers", http.StatusOK, rec.Body.Bytes())
}

// 发送记录的正文：按编号取，响应与规格一致；不存在为 404，编号不对为 400
func TestDeliveryMessage_MatchesSpec(t *testing.T) {
	svc := newStubNotifyService()
	svc.deliveryMessage = &model.NotifyDeliveryMessage{ID: 3, Stored: true, Subject: "[prod] 标题", Body: "正文", Format: "markdown"}
	h := NewNotifyHandler(svc, svc)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/notify/deliveries/{id}/message", h.GetDeliveryMessage)
	call := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	rec := call("/api/v2/notify/deliveries/3/message")
	if rec.Code != http.StatusOK || svc.deliveryMessageID != 3 {
		t.Fatalf("status = %d（查的编号 %d）: %s", rec.Code, svc.deliveryMessageID, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/notify/deliveries/{id}/message", http.StatusOK, rec.Body.Bytes())
	svc.deliveryMessage = nil
	if rec := call("/api/v2/notify/deliveries/4/message"); rec.Code != http.StatusNotFound {
		t.Errorf("不存在应为 404，实际 %d", rec.Code)
	}
	if rec := call("/api/v2/notify/deliveries/x/message"); rec.Code != http.StatusBadRequest {
		t.Errorf("编号不对应为 400，实际 %d", rec.Code)
	}
}
