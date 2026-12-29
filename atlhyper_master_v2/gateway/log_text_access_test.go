package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/agentquery/logstation"
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	aitools "AtlHyper/atlhyper_master_v2/ai/tools"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

func (s *stubRouterSvc) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error) {
	if s.run != nil {
		return s.run(ctx, req, timeout)
	}
	return s.logs.ExecuteCommandSync(ctx, req, timeout)
}

func (s *stubRouterSvc) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return nil, nil
}

// 容器日志的正文与直接看 Pod 日志同一项权限（pod.logs.read）：能看到正文、或能按关键词试出正文里有没有某个词的入口，
// 0 级进不来，1 级查不到容器日志，2 级照旧都有。只数条数的 0 级就能看，两类都数
func TestLogText_ContainerLogsNeedPodLogsRead(t *testing.T) {
	list := func(body string) (int64, bool) {
		var out struct {
			Data struct {
				Total         int64  `json:"total"`
				ContainerLogs *int64 `json:"containerLogs"`
			} `json:"data"`
		}
		_ = json.Unmarshal([]byte(body), &out)
		return out.Data.Total, out.Data.ContainerLogs != nil && *out.Data.ContainerLogs == 1
	}
	headline := func(body string) (int64, bool) {
		var out struct {
			Headline struct {
				Params struct {
					Total int64 `json:"total"`
				} `json:"params"`
			} `json:"headline"`
		}
		_ = json.Unmarshal([]byte(body), &out)
		return out.Headline.Params.Total, true
	}
	const query = "cluster_id=c1&since=1h&query=" + logstation.Word
	entries := []struct {
		name, method, path, body string
		count                    func(string) (int64, bool) // 几条；另说没给的容器日志写明了没有
		// 0 级被拒的状态码；0 = 0 级也能看（只数条数，两类都数）
		denied int
	}{
		{"日志列表", http.MethodPost, "/api/v2/observe/logs/query", `{"cluster_id":"c1","since":"1h"}`, list, http.StatusForbidden},
		{"日志列表按关键词", http.MethodPost, "/api/v2/observe/logs/query", `{"cluster_id":"c1","since":"1h","query":"` + logstation.Word + `"}`, list, http.StatusForbidden},
		{"柱图按关键词", http.MethodGet, "/api/v2/observe/logs/histogram?" + query, "", list, http.StatusForbidden},
		{"日志页那句结论按关键词", http.MethodGet, "/api/v2/insights/logs?" + query, "", headline, http.StatusForbidden},
		{"柱图", http.MethodGet, "/api/v2/observe/logs/histogram?cluster_id=c1&since=1h", "", list, 0},
		{"日志页那句结论", http.MethodGet, "/api/v2/insights/logs?cluster_id=c1&since=1h", "", headline, 0},
	}
	for _, e := range entries {
		for level := middleware.RoleMember; level <= middleware.RoleAdmin; level++ {
			_, h, svc := testRouterWithStub(t)
			svc.logs = &logstation.Station{}
			req := httptest.NewRequest(e.method, e.path, strings.NewReader(e.body))
			req.Header.Set("Authorization", testBearer(int64(level+1)))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if e.denied != 0 && level == middleware.RoleMember {
				if rec.Code != e.denied || len(svc.logs.Seen()) != 0 {
					t.Errorf("%s %d 级：状态 %d，查了 %d 次", e.name, level, rec.Code, len(svc.logs.Seen()))
				}
				continue
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %d 级：状态 %d %s", e.name, level, rec.Code, rec.Body)
			}
			body := rec.Body.String()
			total, said := e.count(body)
			want := int64(2)
			if e.denied != 0 && level < middleware.RoleOperator {
				want = 1
				if !said {
					t.Errorf("%s %d 级：没说另有几条容器日志没给：%s", e.name, level, body)
				}
			}
			if total != want {
				t.Errorf("%s %d 级：%d 条，want %d：%s", e.name, level, total, want, body)
			}
			if want == 1 && strings.Contains(body, logstation.ContainerBody) {
				t.Errorf("%s %d 级：看到了容器日志的正文", e.name, level)
			}
		}
	}
}

// 访客（没登录）与 0 级同样进不来
func TestLogText_GuestDenied(t *testing.T) {
	_, h, svc := testRouterWithStub(t)
	svc.logs = &logstation.Station{}
	for method, path := range map[string]string{
		http.MethodPost: "/api/v2/observe/logs/query",
		http.MethodGet:  "/api/v2/observe/logs/histogram?cluster_id=c1&since=1h&query=" + logstation.Word,
	} {
		req := httptest.NewRequest(method, path, strings.NewReader(`{"cluster_id":"c1"}`))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden || len(svc.logs.Seen()) != 0 {
			t.Errorf("%s %s：状态 %d", method, path, rec.Code)
		}
	}
}

// AI 查日志按调用者的权限：对话是本人、自动调查是看得到报告的那一级（ai.analyze）、MCP 是服务账号的级别
func TestLogText_AITools(t *testing.T) {
	for _, channel := range []toolbase.Channel{toolbase.ChannelChat, toolbase.ChannelAnalysis, toolbase.ChannelPostmortem, toolbase.ChannelMCP} {
		for level := middleware.RoleMember; level <= middleware.RoleAdmin; level++ {
			station := &logstation.Station{}
			reg := toolkit.NewRegistry()
			aitools.Register(reg, aitools.Deps{Commands: station, ToolTimeout: time.Second})
			base, err := toolbase.NewToolBase(reg, stubAudit{}, toolbase.Options{})
			if err != nil {
				t.Fatal(err)
			}
			caller := toolbase.Caller{Actor: toolbase.SystemActor(level), Channel: channel, Allow: func(p string) bool { return middleware.Allowed(level, middleware.Permission(p)) }}
			res, err := base.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", Name: "query_logs", Params: `{"query":"` + logstation.Word + `"}`})
			if level == middleware.RoleMember {
				if !errors.Is(err, toolkit.ErrPermissionDenied) || len(station.Seen()) != 0 {
					t.Errorf("%s 0 级：%v", channel, err)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, want := strings.Contains(res.ForModel, logstation.ContainerBody), level >= middleware.RoleOperator; got != want {
				t.Errorf("%s %d 级：看得到容器日志的正文 = %v，want %v：%s", channel, level, got, want, res.ForModel)
			}
			if strings.Contains(res.ToStore, logstation.ContainerBody) || level >= middleware.RoleOperator && res.ToStore == "" {
				t.Errorf("%s %d 级：容器日志的正文不落库：%q", channel, level, res.ToStore)
			}
		}
	}
	// 自动调查与复盘按谁的权限查，报告与每一步就要那一级才看得到：两处同一级，都不低于容器日志要的那一级
	if audience := middleware.MinLevelFor(middleware.PermAIAnalyze); audience < middleware.MinLevelFor(middleware.PermPodLogsRead) ||
		model.InvestigationPermission != string(middleware.PermAIAnalyze) {
		t.Errorf("看得到调查报告的最低一级 %d 低于容器日志要的一级：报告里引用的容器日志会给到不该看的人", audience)
	}
}

func (s *stubRouterSvc) GetMachine(context.Context, string) (*model.MachineDetail, error) {
	return &model.MachineDetail{ClusterID: "c1", Machine: model.MachineView{Name: "backup-01"}}, nil
}

// 外面的机器的日志与容器日志同一级：没登录、0 级、1 级进不来，也不去问 Station；2 级起看得到
func TestLogText_MachineLogsNeedPodLogsRead(t *testing.T) {
	const guest = -1
	for level := guest; level <= middleware.RoleAdmin; level++ {
		_, h, svc := testRouterWithStub(t)
		asked := ""
		svc.run = func(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
			asked = req.Action
			return &command.Result{Success: true, Output: `{"logs":[{"body":"secret words"}],"total":1}`}, nil
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v2/machines/m1/logs/query", strings.NewReader(`{"since":"1h"}`))
		if level != guest {
			req.Header.Set("Authorization", testBearer(int64(level+1)))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		seen := strings.Contains(rec.Body.String(), "secret words")
		if want := level >= middleware.RoleOperator; seen != want || (rec.Code == http.StatusOK) != want || (asked != "") != want {
			t.Errorf("%d 级：%d，看得到 = %v，问了 %q", level, rec.Code, seen, asked)
		}
	}
}
