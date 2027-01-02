package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/operations"
	settingsquery "AtlHyper/atlhyper_master/api/query/settings"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/atlhyper_master/store/database/repo"
)

// aiModels 模型与密钥的接口接着真的服务与库；每个响应都按规格核对
type aiModels struct {
	t  *testing.T
	db *database.DB
	h  *AIProviderHandler
}

// restOfService 用不到的那些；再包一层，免得和下面两个的方法重名
type restOfService struct{ service.Service }

type aiModelsSvc struct {
	restOfService
	*settingsquery.AdminQuery
	*operations.AdminService
}

func newAIModels(t *testing.T) *aiModels {
	t.Helper()
	if err := repo.SetEncryptionKeys("placeholder-encryption-key-not-real-0000"); err != nil {
		t.Fatal(err)
	}
	db := databasetest.Open(t)
	repo.Init(db, db.Engine.Dialect())
	return &aiModels{t: t, db: db, h: NewAIProviderHandler(&aiModelsSvc{
		AdminQuery:   settingsquery.NewAdminQuery(db.Event, db.Audit, db.AIKey, db.AIProvider, db.AIModel, db.AIRoleBudget),
		AdminService: operations.NewAdminService(db.AIKey, db.AIProvider, db.AIRoleBudget),
	})}
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

func (m *aiModels) call(method, path, body string) *httptest.ResponseRecorder {
	m.t.Helper()
	handle := m.h.ProvidersHandler
	switch {
	case strings.HasPrefix(path, "/api/v2/ai/keys/"):
		handle = m.h.AIKeyHandler
	case path == "/api/v2/ai/keys":
		handle = m.h.AIKeysHandler
	case strings.HasPrefix(path, "/api/v2/ai/providers/"):
		handle = m.h.ProviderHandler
	}
	return postJSON(m.t, handle, method, path, body)
}

// must 应成功：核对状态码与规格，解出响应
func (m *aiModels) must(status int, method, path, body string, out any) {
	m.t.Helper()
	rec := m.call(method, path, body)
	if rec.Code != status {
		m.t.Fatalf("%s %s %s：%d %s", method, path, body, rec.Code, rec.Body)
	}
	contract.AssertValid(m.t, method, patternOf(path), status, rec.Body.Bytes())
	if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
		m.t.Fatal(err)
	}
}

// refused 应拒绝：状态码、标在哪一项、哪种原因
func (m *aiModels) refused(status int, method, path, body, field, problem string) {
	m.t.Helper()
	rec := m.call(method, path, body)
	var got struct{ Field, Problem string }
	if _ = json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != status || got.Field != field || got.Problem != problem {
		m.t.Errorf("%s %s %s：%d %s，应为 %d %s / %s", method, path, body, rec.Code, rec.Body, status, field, problem)
		return
	}
	contract.AssertValid(m.t, method, patternOf(path), status, rec.Body.Bytes())
}

// patternOf 具体路径 → 规格里的路径
func patternOf(path string) string {
	for _, prefix := range []string{"/api/v2/ai/keys/", "/api/v2/ai/providers/"} {
		if strings.HasPrefix(path, prefix) {
			return prefix + "{id}"
		}
	}
	return path
}

func (m *aiModels) key(body string) AIKeyResponse {
	m.t.Helper()
	var out AIKeyResponse
	m.must(http.StatusCreated, http.MethodPost, "/api/v2/ai/keys", body, &out)
	return out
}

func (m *aiModels) list() ProviderListResponse {
	m.t.Helper()
	var out ProviderListResponse
	m.must(http.StatusOK, http.MethodGet, "/api/v2/ai/providers", "", &out)
	return out
}

// storedKey / storedModel 库里已有的（不经接口：新建时不可选的厂商也要有）
func (m *aiModels) storedKey(vendor, apiKey, baseURL string) int64 {
	m.t.Helper()
	k := &database.AIKey{Provider: vendor, APIKey: apiKey, BaseURL: baseURL}
	if err := m.db.AIKey.Create(context.Background(), k); err != nil {
		m.t.Fatal(err)
	}
	return k.ID
}

func (m *aiModels) storedModel(name string, keyID int64) int64 {
	m.t.Helper()
	p := &database.AIProvider{Name: name, KeyID: keyID, Model: "m"}
	if err := m.db.AIProvider.Create(context.Background(), p); err != nil {
		m.t.Fatal(err)
	}
	return p.ID
}

// stored 库里这把密钥现在的样子（解开的）
func (m *aiModels) stored(id int64) *database.AIKey {
	m.t.Helper()
	k, err := m.db.AIKey.GetByID(context.Background(), id)
	if err != nil {
		m.t.Fatal(err)
	}
	return k
}

// postJSON 经过与线上相同的路由模式调用（路径参数照常解析）
func postJSON(t *testing.T, h http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	for _, pattern := range []string{"/api/v2/ai/providers", "/api/v2/ai/providers/{id}", "/api/v2/ai/providers/{id}/roles",
		"/api/v2/ai/budgets", "/api/v2/ai/budgets/{role}", "/api/v2/ai/keys", "/api/v2/ai/keys/{id}"} {
		mux.HandleFunc(pattern, h)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

// keyVanishes 接口看过密钥还在之后、写下去之前，那把密钥刚好被删掉
type keyVanishes struct {
	*aiModelsSvc
	keys database.AIKeyRepository
}

func (s keyVanishes) CreateAIProvider(ctx context.Context, p *database.AIProvider) error {
	_, _ = s.keys.DeleteUnused(ctx, p.KeyID)
	return s.aiModelsSvc.CreateAIProvider(ctx, p)
}

func (s keyVanishes) UpdateAIProvider(ctx context.Context, p *database.AIProvider) error {
	_, _ = s.keys.DeleteUnused(ctx, p.KeyID)
	return s.aiModelsSvc.UpdateAIProvider(ctx, p)
}

// 选好的密钥刚被别人删掉：与选了没有的密钥一样说，不算服务端出错；已有的那个模型还用着原来的
func TestAIModel_KeyDeletedMeanwhile(t *testing.T) {
	m := newAIModels(t)
	m.h.svc = keyVanishes{m.h.svc.(*aiModelsSvc), m.db.AIKey}
	kept := m.storedKey("anthropic", "", "")
	id := m.storedModel("主力", kept)
	m.refused(http.StatusBadRequest, http.MethodPost, "/api/v2/ai/providers",
		`{"name":"新的","model":"m","keyId":`+itoa(m.storedKey("anthropic", "", ""))+`}`, "keyId", "not_allowed")
	m.refused(http.StatusBadRequest, http.MethodPut, "/api/v2/ai/providers/"+itoa(id),
		`{"keyId":`+itoa(m.storedKey("anthropic", "", ""))+`}`, "keyId", "not_allowed")
	if got := m.list().Providers; len(got) != 1 || got[0].KeyID != kept {
		t.Errorf("模型应只有原来那一个、还用着原来的密钥：%+v", got)
	}
}
