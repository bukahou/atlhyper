package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

type codeSnaps struct{ snap *cluster.ClusterSnapshot }

func (s codeSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.snap, nil }

type codeRegs struct{ rows []database.CodeRegistration }

func (r *codeRegs) List(context.Context) ([]database.CodeRegistration, error) { return r.rows, nil }
func (r *codeRegs) Upsert(_ context.Context, rows []database.CodeRegistration) error {
	r.rows = append(r.rows, rows...)
	return nil
}
func (r *codeRegs) Delete(_ context.Context, ns, svc string, env *string) (bool, error) {
	for i, x := range r.rows {
		if x.Namespace == ns && x.Service == svc && (x.Env == nil) == (env == nil) {
			r.rows = append(r.rows[:i], r.rows[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

type codeImages map[string]imagemeta.Meta

func (m codeImages) Lookup(d string, _ imagemeta.Platform) (imagemeta.Meta, bool) {
	v, ok := m[d]
	return v, ok
}

const codeDigest = "sha256:aaaa000000000000000000000000000000000000000000000000000000000000"

func codeSourcesUnderTest() *CodeSourcesHandler {
	snap := &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Name: "checkout-1", Namespace: "shop-run", OwnerKind: "Deployment", OwnerName: "checkout"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop-run", Name: "checkout-1-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-1"},
			Containers: []cluster.PodContainerDetail{{Name: "app", SpecImage: "ghcr.io/example-org/checkout:dev-1111111", ImageID: "ghcr.io/example-org/checkout@" + codeDigest}}}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-run",
			WorkloadKind: "Deployment", WorkloadName: "checkout"}}},
	}
	l := codelocate.NewCodeLocator(codelocate.Deps{Snapshots: codeSnaps{snap}, Registrations: &codeRegs{},
		Images: codeImages{codeDigest: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/shop", Revision: "1111111"}}})
	return NewCodeSourcesHandler(l)
}

func serveCode(h http.HandlerFunc, pattern, method, target, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc(method+" "+pattern, h)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, target, strings.NewReader(body)))
	return rec
}

// 一览、详情、登记、删登记的响应与规格一致；登记不合格时说第几项、什么原因；没见过的服务详情 404
func TestCodeSources_MatchSpec(t *testing.T) {
	h := codeSourcesUnderTest()
	rec := serveCode(h.List, "/api/v2/code/sources", http.MethodGet, "/api/v2/code/sources?cluster_id=cluster-a", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"repoBasis":"image"`) {
		t.Fatalf("一览：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/code/sources", rec.Code, rec.Body.Bytes())

	rec = serveCode(h.Detail, "/api/v2/code/sources/{namespace}/{name}", http.MethodGet, "/api/v2/code/sources/shop/checkout?cluster_id=cluster-a&env=dev", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"k8sNamespace":"shop-run"`) {
		t.Fatalf("详情：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/code/sources/{namespace}/{name}", rec.Code, rec.Body.Bytes())
	rec = serveCode(h.Detail, "/api/v2/code/sources/{namespace}/{name}", http.MethodGet, "/api/v2/code/sources/shop/nope?cluster_id=cluster-a", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("没见过的服务：%d", rec.Code)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/code/sources/{namespace}/{name}", rec.Code, rec.Body.Bytes())

	body := `{"clusterId":"cluster-a","items":[{"namespace":"shop","service":"checkout","environment":"dev","repo":"example-org/other","subdir":"svc"}]}`
	rec = serveCode(h.Register, "/api/v2/code/registrations", http.MethodPut, "/api/v2/code/registrations", body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "differs_from_discovered") {
		t.Fatalf("登记：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodPut, "/api/v2/code/registrations", rec.Code, rec.Body.Bytes())
	bad := `{"clusterId":"cluster-a","items":[{"namespace":"shop","service":"checkout","repo":"example-org/x"},{"namespace":"shop","service":"nope","repo":"example-org/x"}]}`
	rec = serveCode(h.Register, "/api/v2/code/registrations", http.MethodPut, "/api/v2/code/registrations", bad)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"problem":"service_not_seen"`) || !strings.Contains(rec.Body.String(), `"index":1`) {
		t.Errorf("没见过的服务：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodPut, "/api/v2/code/registrations", rec.Code, rec.Body.Bytes())
	rec = serveCode(h.Register, "/api/v2/code/registrations", http.MethodPut, "/api/v2/code/registrations", `{"items":[]}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("缺集群：%d", rec.Code)
	}

	rec = serveCode(h.Unregister, "/api/v2/code/registrations/{namespace}/{name}", http.MethodDelete, "/api/v2/code/registrations/shop/checkout?env=dev", "")
	if rec.Code != http.StatusOK {
		t.Errorf("删登记：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodDelete, "/api/v2/code/registrations/{namespace}/{name}", rec.Code, rec.Body.Bytes())
	rec = serveCode(h.Unregister, "/api/v2/code/registrations/{namespace}/{name}", http.MethodDelete, "/api/v2/code/registrations/shop/checkout", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("没有这条：%d", rec.Code)
	}
}
