package observe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/model"
)

// storedQuery 记下向存着的历史问了什么
type storedQuery struct {
	seriesQuery
	asked    *[]string
	machines *model.NodeMetricsHistoryResponse
	err      error
}

func (q storedQuery) MachineHistory(_ context.Context, clusterID, node string, from, to time.Time) (*model.NodeMetricsHistoryResponse, error) {
	*q.asked = append(*q.asked, strings.Join([]string{clusterID, node, from.Format(time.RFC3339), to.Format(time.RFC3339)}, " "))
	if q.machines == nil {
		return nil, q.err
	}
	out := *q.machines
	return &out, q.err
}

func storedMachines(start, end time.Time) *model.NodeMetricsHistoryResponse {
	low, high := 1.0, 9.5
	points := []model.TimeSeriesPoint{{Timestamp: start.Format(time.RFC3339), Value: 4, Min: &low, Max: &high, Hours: 14}}
	return &model.NodeMetricsHistoryResponse{NodeName: "node-1", Start: start, End: end, NICDrops: []model.NICDropMark{},
		HistorySpan: model.HistorySpan{Source: model.HistoryStored, StepSeconds: 86400, DataFrom: &start},
		Data:        map[string][]model.TimeSeriesPoint{"cpu": points},
		Mounts:      []model.MountHistory{{Mount: "/", Device: "/dev/sda1", TotalBytes: 1, Used: points}},
		Disks:       []model.DiskHistory{{Device: "sda", Primary: true, Read: points, Write: points}}}
}

// longHistoryRoutes 节点与机器两条路
func longHistoryRoutes(q storedQuery, ops ObserveOps, drops NodeChanges) map[string]func(query string) *httptest.ResponseRecorder {
	nas := listedMachine{&model.MachineDetail{ClusterID: "c1", Machine: model.MachineView{Name: "nas"}}}
	h, mux := NewNodeMetricsHandler(q, ops, drops, nas), http.NewServeMux()
	mux.HandleFunc("GET /api/v2/node-metrics/{name}/history", h.History)
	mux.HandleFunc("GET /api/v2/machines/{id}/history", h.MachineHistory)
	get := func(path string) func(string) *httptest.ResponseRecorder {
		return func(query string) *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+"?cluster_id=c1&"+query, nil))
			return rec
		}
	}
	return map[string]func(string) *httptest.ResponseRecorder{
		"/api/v2/node-metrics/{name}/history": get("/api/v2/node-metrics/node-1/history"), "/api/v2/machines/{id}/history": get("/api/v2/machines/m1/history")}
}

func spanQuery(from, to time.Time) string {
	return "start=" + from.Format(time.RFC3339) + "&end=" + to.Format(time.RFC3339)
}

// 起点早于 8 天的由存着的回答，⛔ 不下发；以内的照旧现查
func TestLongHistory_WhoAnswers(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	hosts := map[string]string{"/api/v2/node-metrics/{name}/history": "node-1", "/api/v2/machines/{id}/history": "machine/nas"}
	for name, c := range map[string]struct {
		query  string
		stored bool
	}{
		"一年":         {spanQuery(now.Add(-365*24*time.Hour), now), true},
		"上个月的两天":     {spanQuery(now.Add(-30*24*time.Hour), now.Add(-28*24*time.Hour)), true},
		"8 天多一点":     {spanQuery(now.Add(-8*24*time.Hour-time.Minute), now), true},
		"最近 30 天":    {"hours=720", true},
		"7 天":        {spanQuery(now.Add(-7*24*time.Hour), now), false},
		"最近 7 天":     {"hours=168", false},
		"最近 8 天里的一段": {spanQuery(now.Add(-7*24*time.Hour-12*time.Hour), now.Add(-7*24*time.Hour)), false},
	} {
		var asked []string
		ops := &historyOps{from: now.Add(-7 * 24 * time.Hour)}
		drops := &nicChanges{}
		for path, get := range longHistoryRoutes(storedQuery{asked: &asked, machines: storedMachines(now.Add(-400*24*time.Hour), now)}, ops, drops) {
			asked, ops.asked = nil, nil
			rec := get(c.query)
			var got model.NodeMetricsHistoryResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("%s %s：%d %s", name, path, rec.Code, rec.Body)
			}
			if contract.AssertValid(t, http.MethodGet, path, http.StatusOK, rec.Body.Bytes()); c.stored {
				contract.AssertResponse(t, http.MethodGet, path, http.StatusOK, rec.Body.Bytes(), "nicDrops[].*")
			}
			if c.stored != (len(asked) == 1) || c.stored == (len(ops.asked) == 1) || (got.Source == model.HistoryStored) != c.stored {
				t.Errorf("%s %s：存着的问了 %d 次、Station 问了 %d 次，来源 %q", name, path, len(asked), len(ops.asked), got.Source)
			}
			if c.stored && !strings.HasPrefix(asked[0], "c1 "+hosts[path]+" ") {
				t.Errorf("%s %s 问的是 %s", name, path, asked[0])
			}
			if strings.Contains(path, "machines") == (len(got.NICDrops) > 0) {
				t.Errorf("%s %s：网卡断开的记录只有节点有：%+v", name, path, got.NICDrops)
			}
			if !c.stored && (strings.Contains(rec.Body.String(), "stepSeconds") || strings.Contains(rec.Body.String(), `"min"`)) {
				t.Errorf("%s %s：现查的多了东西：%s", name, path, rec.Body)
			}
		}
	}
}

// 网卡断开过的标记照给，范围跟着实际给的那一段
func TestLongHistory_NICDrops(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	start := now.Add(-101 * 24 * time.Hour)
	var asked []string
	drops := &nicChanges{}
	rec := longHistoryRoutes(storedQuery{asked: &asked, machines: storedMachines(start, now)}, nil, drops)["/api/v2/node-metrics/{name}/history"](spanQuery(now.Add(-100*24*time.Hour), now))
	if !strings.Contains(rec.Body.String(), `"nic":"eno1"`) || !drops.asked.From.Equal(start) || !drops.asked.To.Equal(now) || drops.asked.Kinds[0] != changes.KindNodeNICDown {
		t.Errorf("网卡断开的标记：%+v %s", drops.asked, rec.Body)
	}
}

func TestLongHistory_BadParams(t *testing.T) {
	now := time.Now().UTC()
	for name, c := range map[string]struct{ query, says string }{
		"超过一年":      {spanQuery(now.Add(-366*24*time.Hour), now), "365 天"},
		"写反了":       {spanQuery(now.Add(-20*24*time.Hour), now.Add(-30*24*time.Hour)), "早于"},
		"只写了一头":     {"start=" + now.Add(-20*24*time.Hour).Format(time.RFC3339), "成对"},
		"结束在很久以后":   {spanQuery(now.Add(-time.Hour), now.Add(20*24*time.Hour)), "8 天"},
		"很久以前到很久以后": {spanQuery(now.Add(-300*24*time.Hour), now.Add(300*24*time.Hour)), "365 天"},
	} {
		var asked []string
		ops := &historyOps{}
		for path, get := range longHistoryRoutes(storedQuery{asked: &asked}, ops, nil) {
			rec := get(c.query)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.says) || len(asked)+len(ops.asked) > 0 {
				t.Errorf("%s %s：%d %s", name, path, rec.Code, rec.Body)
			}
		}
	}
}

// 库读不出来是 500，不是一张空图
func TestLongHistory_ReadFails(t *testing.T) {
	now := time.Now().UTC()
	var asked []string
	for path, get := range longHistoryRoutes(storedQuery{asked: &asked, err: errors.New("disk I/O error")}, nil, nil) {
		if rec := get(spanQuery(now.Add(-20*24*time.Hour), now)); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "disk I/O") {
			t.Errorf("%s：%d %s", path, rec.Code, rec.Body)
		}
	}
}
