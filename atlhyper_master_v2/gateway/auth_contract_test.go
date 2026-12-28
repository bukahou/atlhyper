package gateway

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/federation"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/auth/externallogin"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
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
	handler.GetPermissionTable(rec, httptest.NewRequest(http.MethodGet, "/api/v2/auth/permissions", nil))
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

// 规格里外部登录失败的原因就是内核会给的那七种（页面的说法按规格生成的类型写齐）
func TestAPISpec_ExternalLoginReasonsMatchKernel(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	var inSpec []string
	for _, v := range spec.Components.Schemas["ExternalLoginFailureReason"].Value.Enum {
		inSpec = append(inSpec, v.(string))
	}
	kernel := []string{federation.ReasonCancelled, federation.ReasonState, federation.ReasonUpstream, federation.ReasonUnavailable,
		federation.ReasonBanned, federation.ReasonNotAdmitted, federation.ReasonInternal}
	if !slices.Equal(inSpec, kernel) {
		t.Errorf("规格 %v\n内核 %v", inSpec, kernel)
	}
}
