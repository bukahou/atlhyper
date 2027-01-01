package gateway

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"AtlHyper/api/contract"
	accountHandler "AtlHyper/atlhyper_master/api/gateway/handler/account"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/store/database"
)

// 规格里的权限枚举与权限表一致（前端的权限类型由规格生成）
func TestAPISpec_PermissionEnumMatchesTable(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	ref := spec.Components.Schemas["Permission"]
	if ref == nil || ref.Value == nil {
		t.Fatal("规格里没有 Permission")
	}
	var inSpec, inTable []string
	for _, v := range ref.Value.Enum {
		inSpec = append(inSpec, v.(string))
	}
	for _, g := range middleware.PermissionTable() {
		inTable = append(inTable, string(g.Permission))
	}
	slices.Sort(inSpec)
	slices.Sort(inTable)
	if !slices.Equal(inSpec, inTable) {
		t.Errorf("规格 %v\n权限表 %v", inSpec, inTable)
	}
}

// 规格里写的「每个权限最低要几级」与权限表一致：不经 Go 的一方（浏览器测试的假后端）按它裁剪，不另抄一份
func TestAPISpec_PermissionLevelsMatchTable(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	inSpec, _ := spec.Components.Schemas["Permission"].Value.Extensions["x-min-levels"].(map[string]any)
	inTable := map[string]any{}
	for _, g := range middleware.PermissionTable() {
		inTable[string(g.Permission)] = float64(g.MinLevel)
	}
	if !maps.Equal(inSpec, inTable) {
		t.Errorf("规格 %v\n权限表 %v", inSpec, inTable)
	}
}

// 权限表与登录方式（没启用外部登录时为空列表）的响应与规格一致
func TestAuthPublicEndpoints_MatchSpec(t *testing.T) {
	rec := httptest.NewRecorder()
	accountHandler.GetPermissionTable(rec, httptest.NewRequest(http.MethodGet, "/api/v2/auth/permissions", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d", rec.Code)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/auth/permissions", http.StatusOK, rec.Body.Bytes())

	var none *externallogin.ExternalLogin
	rec = httptest.NewRecorder()
	none.Providers(rec, httptest.NewRequest(http.MethodGet, "/api/v2/auth/providers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d", rec.Code)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/auth/providers", http.StatusOK, rec.Body.Bytes())
}

// 规格里外部登录没让进来的原因就是代码会给的那几种：内核的七种与本系统的四种（页面的说法按规格生成的类型写齐）
func TestAPISpec_ExternalLoginReasonsMatchCode(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	var inSpec []string
	for _, v := range spec.Components.Schemas["ExternalLoginFailureReason"].Value.Enum {
		inSpec = append(inSpec, v.(string))
	}
	if !slices.Equal(inSpec, externallogin.Reasons()) {
		t.Errorf("规格 %v\n代码 %v", inSpec, externallogin.Reasons())
	}
}

// 规格里「给成员寄的信」的几种取值就是代码会写的那几种（页面的说法按规格生成的类型写齐）
func TestAPISpec_AccountMailMatchesCode(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string][]any{
		"kind":   {database.AccountMailFirstPassword, database.AccountMailForgotPassword, database.AccountMailChangePassword, database.AccountMailAddEmail, database.AccountMailEmailChanged},
		"status": {database.AccountMailSending, database.AccountMailSuccess, database.AccountMailFailed},
		"errorKind": {"", channel.SendErrorTimeout, channel.SendErrorUnreachable, channel.SendErrorRejected, channel.SendErrorAuth, channel.SendErrorConfig, channel.SendErrorOther,
			database.AccountMailHourlyLimit},
	} {
		if got := spec.Components.Schemas["AccountMail"].Value.Properties[field].Value.Enum; !slices.Equal(got, want) {
			t.Errorf("%s：规格 %v\n代码 %v", field, got, want)
		}
	}
}
