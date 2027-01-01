// Package agentquerytest 测试用：只会答 query_logs 的 Station，库里两条日志，一条应用的、一条容器的，正文都带 Word。
// 每个读得到日志正文的入口都拿它查一遍，看没有 Pod 日志权限的人拿不拿得到容器那一条。
package agentquerytest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
	logmodel "AtlHyper/model/log"
)

// 两条日志的正文；Word 两条里都有（按它数条数能试出容器那一条的正文）
const (
	Word          = "marker"
	AppBody       = "app marker: order rejected"
	ContainerBody = "container marker: raw output"
)

// Station 记下收到的查询
type Station struct {
	// Old 旧版 Station：不认「只要应用日志」，照旧两类都给、不带回执
	Old bool

	mu   sync.Mutex
	seen []command.QueryLogsParams
}

// Seen 收到过的查询
func (s *Station) Seen() []command.QueryLogsParams {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]command.QueryLogsParams(nil), s.seen...)
}

// ExecuteCommandSync 满足各处的指令接口
func (s *Station) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	if req.Action != command.ActionQueryLogs {
		return nil, fmt.Errorf("只会答日志查询，收到 %s", req.Action)
	}
	var p command.QueryLogsParams
	if err := command.ParseParams(req.Params, &p); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.seen = append(s.seen, p)
	s.mu.Unlock()

	appOnly := p.Kind == command.LogKindApp && !s.Old
	at := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	rows := []logmodel.Entry{{Timestamp: at, Severity: "INFO", ServiceName: "checkout", Body: AppBody, TraceId: p.TraceID}}
	if !appOnly {
		rows = append(rows, logmodel.Entry{Timestamp: at, Severity: "INFO", Body: ContainerBody, Resource: map[string]string{"k8s.pod.name": "db-0"}})
	}
	kept := rows[:0]
	for _, r := range rows {
		if strings.Contains(r.Body, p.Query) && (p.Service == "" || r.ServiceName == p.Service) {
			kept = append(kept, r)
		}
	}
	var withheld *int64
	if appOnly {
		one := int64(1)
		withheld = &one
	}
	var out any = logmodel.QueryResult{Logs: kept, Total: int64(len(kept)), ContainerLogs: withheld}
	if p.SubAction == command.LogsHistogram {
		h := logmodel.HistogramResult{IntervalMs: 60_000, Buckets: []logmodel.HistogramBucket{}, ContainerLogs: withheld}
		for _, r := range kept {
			h.Buckets = append(h.Buckets, logmodel.HistogramBucket{Timestamp: r.Timestamp, Severity: r.Severity, Count: 1})
			h.Services = append(h.Services, logmodel.ServiceEnvCount{Service: r.ServiceName, Count: 1})
		}
		h.Points, h.Total, h.Levels = logmodel.HistogramPoints(h.Buckets)
		out = h
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return &command.Result{Success: true, Output: string(b)}, nil
}
