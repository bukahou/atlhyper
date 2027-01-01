package settings

import (
	"context"
	"net/http"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler/handlertest"
	"AtlHyper/atlhyper_master/shared/model"
)

type aboutStub struct{ about *model.AboutResponse }

func (s aboutStub) GetAbout(context.Context) (*model.AboutResponse, error) { return s.about, nil }

// 关于页：每种组件状态都合规；没有集群时 agents 是空数组
func TestAbout_MatchesSpec(t *testing.T) {
	const path = "/api/v2/about"
	full := &model.AboutResponse{
		Master:        model.AboutMaster{Version: "dev-1a2b3c4", Commit: "1a2b3c4d5e6f", StartedAt: "2026-11-18T05:32:00Z"},
		SchemaVersion: 8,
		Agents:        []model.AboutAgent{{ClusterID: "demo-east", Version: "unknown", Status: "online", LastSeen: "2026-11-30T05:31:48Z"}},
		Components: []model.AboutComponent{
			{Key: "master", State: model.ComponentOK, Detail: model.AboutDetail{Code: "about.master_running", Params: map[string]any{"uptimeSeconds": 1036800}}},
			{Key: "telemetry:demo-east", State: model.ComponentWarn, Detail: model.AboutDetail{Code: "about.telemetry_stale", Params: map[string]any{"signals": []string{"logs"}}}},
			{Key: "llm", State: model.ComponentUnknown, Detail: model.AboutDetail{Code: "about.llm_not_configured", Params: map[string]any{}}},
		},
	}
	contract.AssertValid(t, http.MethodGet, path, http.StatusOK, handlertest.Get(t, NewAboutHandler(aboutStub{full}).Get, path))
	empty := &model.AboutResponse{Master: model.AboutMaster{Version: "local", StartedAt: "2026-11-30T00:00:00Z"}, Agents: []model.AboutAgent{}, Components: []model.AboutComponent{}}
	contract.AssertValid(t, http.MethodGet, path, http.StatusOK, handlertest.Get(t, NewAboutHandler(aboutStub{empty}).Get, path))
}
