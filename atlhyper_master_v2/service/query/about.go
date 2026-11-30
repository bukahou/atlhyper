// atlhyper_master_v2/service/query/about.go
// QueryAbout 实现 — 设置 · 关于：版本与各部分状态
package query

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/agent"
)

// freshnessReader 各集群的信号新鲜度（OTelQuery 提供）
type freshnessReader interface {
	GetSignalFreshness(ctx context.Context, clusterID string) (*model.FreshnessResponse, error)
}

// AboutQuery 关于页（满足 service.QueryAbout）
type AboutQuery struct {
	store         datahub.Store
	freshness     freshnessReader
	providers     database.AIProviderRepository
	schemaVersion int64
	startedAt     time.Time
	clock         func() time.Time
}

// AboutDeps 关于页所需：启动时就定下的版本与时间，加上几个读取来源
type AboutDeps struct {
	SchemaVersion int64
	StartedAt     time.Time
}

// NewAboutQuery 创建 AboutQuery
func NewAboutQuery(store datahub.Store, freshness freshnessReader, providers database.AIProviderRepository, deps AboutDeps) *AboutQuery {
	return &AboutQuery{store: store, freshness: freshness, providers: providers,
		schemaVersion: deps.SchemaVersion, startedAt: deps.StartedAt, clock: time.Now}
}

// GetAbout 版本与各部分状态。某一部分取不到时它显示为 unknown，不让整页失败
func (q *AboutQuery) GetAbout(ctx context.Context) (*model.AboutResponse, error) {
	in := aboutInput{
		now:           q.clock().UTC(),
		masterVersion: buildinfo.Version(),
		masterCommit:  buildinfo.Commit(),
		startedAt:     q.startedAt,
		schemaVersion: q.schemaVersion,
		freshness:     map[string]*model.FreshnessResponse{},
	}
	agents, err := q.store.ListAgents()
	if err != nil {
		return nil, err
	}
	in.agents = agents
	for _, a := range agents {
		if a.Status != agent.StatusOnline {
			continue
		}
		if f, err := q.freshness.GetSignalFreshness(ctx, a.ClusterID); err == nil {
			in.freshness[a.ClusterID] = f
		}
	}
	if providers, err := q.providers.List(ctx); err == nil {
		in.providers = providers
	} else {
		in.providersErr = true
	}
	out := buildAbout(in)
	return &out, nil
}

type aboutInput struct {
	now           time.Time
	masterVersion string
	masterCommit  string
	startedAt     time.Time
	schemaVersion int64
	agents        []agent.AgentInfo
	freshness     map[string]*model.FreshnessResponse // 只有在线的集群
	providers     []*database.AIProvider
	providersErr  bool
}

func detail(code string, params map[string]any) model.AboutDetail {
	if params == nil {
		params = map[string]any{}
	}
	return model.AboutDetail{Code: code, Params: params}
}

// buildAbout 把各来源拼成关于页（纯函数，可测）
func buildAbout(in aboutInput) model.AboutResponse {
	utc := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	out := model.AboutResponse{
		Master:        model.AboutMaster{Version: in.masterVersion, Commit: in.masterCommit, StartedAt: utc(in.startedAt)},
		SchemaVersion: in.schemaVersion,
		Agents:        []model.AboutAgent{},
		Components: []model.AboutComponent{{
			Key: "master", State: model.ComponentOK,
			Detail: detail("about.master_running", map[string]any{"uptimeSeconds": int64(in.now.Sub(in.startedAt).Seconds())}),
		}},
	}

	agents := append([]agent.AgentInfo(nil), in.agents...)
	sort.Slice(agents, func(i, j int) bool { return agents[i].ClusterID < agents[j].ClusterID })
	var telemetry []model.AboutComponent
	for _, a := range agents {
		version := a.Version
		if version == "" {
			version = buildinfo.Unknown
		}
		online := a.Status == agent.StatusOnline
		status := "offline"
		if online {
			status = "online"
		}
		out.Agents = append(out.Agents, model.AboutAgent{ClusterID: a.ClusterID, Version: version, Status: status, LastSeen: utc(a.LastHeartbeat)})

		ago := map[string]any{"lastSeenSeconds": int64(in.now.Sub(a.LastHeartbeat).Seconds())}
		c := model.AboutComponent{Key: "agent:" + a.ClusterID, State: model.ComponentOK, Detail: detail("about.agent_online", ago)}
		if !online {
			c.State, c.Detail = model.ComponentDown, detail("about.agent_offline", ago)
		}
		out.Components = append(out.Components, c)

		if online {
			telemetry = append(telemetry, telemetryComponent(a.ClusterID, in.freshness[a.ClusterID]))
		}
	}
	out.Components = append(out.Components, telemetry...)
	out.Components = append(out.Components, llmComponent(in.providers, in.providersErr))
	return out
}

// telemetryComponent 采集链路：metrics 停了是挂了；有信号旧了是要注意
func telemetryComponent(clusterID string, f *model.FreshnessResponse) model.AboutComponent {
	c := model.AboutComponent{Key: "telemetry:" + clusterID}
	switch {
	case f == nil:
		c.State, c.Detail = model.ComponentUnknown, detail("about.telemetry_unknown", nil)
	case !f.CollectorHealthy:
		c.State, c.Detail = model.ComponentDown, detail("about.telemetry_down", nil)
	default:
		var stale []string
		for _, s := range f.Signals {
			if s.Status == model.FreshnessStale {
				stale = append(stale, s.Signal)
			}
		}
		if len(stale) > 0 {
			c.State, c.Detail = model.ComponentWarn, detail("about.telemetry_stale", map[string]any{"signals": stale})
		} else {
			c.State, c.Detail = model.ComponentOK, detail("about.telemetry_ok", nil)
		}
	}
	return c
}

// llmComponent 大模型：有一家正常就算正常
func llmComponent(providers []*database.AIProvider, readErr bool) model.AboutComponent {
	c := model.AboutComponent{Key: "llm"}
	switch {
	case readErr:
		c.State, c.Detail = model.ComponentUnknown, detail("about.llm_unknown", nil)
	case len(providers) == 0:
		c.State, c.Detail = model.ComponentUnknown, detail("about.llm_not_configured", nil)
	default:
		for _, p := range providers {
			if p.Status == "healthy" {
				c.State, c.Detail = model.ComponentOK, detail("about.llm_ok", map[string]any{"provider": p.Name})
				return c
			}
		}
		p := providers[0]
		c.State, c.Detail = model.ComponentWarn, detail("about.llm_degraded", map[string]any{"provider": p.Name, "status": p.Status})
	}
	return c
}
