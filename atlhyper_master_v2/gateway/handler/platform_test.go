package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakePlatformHealth struct{ asked string }

func (f *fakePlatformHealth) PlatformHealth(_ context.Context, clusterID string) model.PlatformHealth {
	f.asked = clusterID
	at := "2026-01-01T00:00:00Z"
	return model.PlatformHealth{CheckedAt: &at, FromNode: "node-1", Tone: model.ToneCrit, Rows: []model.PlatformRow{
		{Key: model.PlatformRowNodeNetwork, Tone: model.ToneCrit, Text: model.NewPhrase(model.PlatformNetworkBroken, map[string]any{"node": "node-2", "from": "node-1"}), Subject: "_cluster/node/node-2", IncidentID: "inc-1"},
		{Key: model.PlatformRowDNS, Tone: model.ToneUnknown, Text: model.NewPhrase(model.PlatformDNSNoDomain, nil)},
	}, Drops: &model.PlatformDrops{Tone: model.ToneWarn, Lines: []model.Phrase{model.NewPhrase(model.PlatformDropsNew, map[string]any{"node": "node-2", "reason": "policy_denied", "minutes": 10, "count": 57})},
		Items: []model.PlatformDropItem{{Node: "node-2", Count: 57}}}} // Items 不出现在回应里
}

func TestPlatformHealth_Responses(t *testing.T) {
	const path = "/api/v2/observe/platform"
	serve := func(svc PlatformHealth, query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		NewPlatformHandler(svc).Health(rec, httptest.NewRequest(http.MethodGet, path+query, nil))
		return rec
	}
	f := &fakePlatformHealth{}
	rec := serve(f, "?cluster_id=c1")
	if rec.Code != http.StatusOK || f.asked != "c1" {
		t.Fatalf("%d %s（问的集群 %q）", rec.Code, rec.Body, f.asked)
	}
	contract.AssertResponse(t, http.MethodGet, path, http.StatusOK, rec.Body.Bytes())
	for status, rec := range map[int]*httptest.ResponseRecorder{http.StatusBadRequest: serve(f, ""), http.StatusNotFound: serve(nil, "?cluster_id=c1")} {
		if rec.Code != status {
			t.Fatalf("状态码 %d，应为 %d", rec.Code, status)
		}
		contract.AssertResponse(t, http.MethodGet, path, status, rec.Body.Bytes())
	}
}

// 规格里的说法代码、几行的键与代码里的是同一组
func TestPlatformCodes_MatchSpec(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	enum := func(values []any) (out []string) {
		for _, v := range values {
			out = append(out, v.(string))
		}
		return out
	}
	inSpec, inCode := slices.Sorted(slices.Values(enum(spec.Components.Schemas["PlatformCode"].Value.Enum))), slices.Sorted(slices.Values(model.PlatformCodes()))
	if !slices.Equal(inSpec, inCode) {
		t.Errorf("规格 %v\n代码 %v", inSpec, inCode)
	}
	if got := enum(spec.Components.Schemas["PlatformRow"].Value.Properties["key"].Value.Enum); !slices.Equal(slices.DeleteFunc(got, func(k string) bool { return k == model.PlatformRowDatastore }), model.PlatformRowKeys) || len(got) != len(model.PlatformRowKeys)+1 {
		t.Errorf("各行的键：规格 %v，代码 %v", got, model.PlatformRowKeys)
	}
}
