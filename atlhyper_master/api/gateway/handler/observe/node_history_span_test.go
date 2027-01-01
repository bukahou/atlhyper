package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

// historyOps 记下问 Station 的参数；给回去的是从起点往后每分钟一个点，一直到很后面（旧的 Station 不认得起止）
type historyOps struct {
	from  time.Time
	asked []map[string]any
}

func (o *historyOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	o.asked = append(o.asked, req.Params)
	points := make([]metrics.Point, 120)
	for i := range points {
		points[i] = metrics.Point{Timestamp: o.from.Add(time.Duration(i-10) * time.Minute), Value: float64(i)}
	}
	raw, err := json.Marshal(map[string][]metrics.Point{"cpu": points, "memory": {}})
	return &command.Result{Success: true, Output: string(raw)}, err
}

// 写明从什么时候到什么时候：节点与机器都只给那一段的，不管 Station 认不认得起止；快照里最近一小时的不拿来顶
func TestNodeHistory_FixedSpan(t *testing.T) {
	from := time.Now().UTC().Add(-50 * time.Hour).Truncate(time.Minute)
	span := "&start=" + from.Format(time.RFC3339) + "&end=" + from.Add(20*time.Minute).Format(time.RFC3339)
	for name, serve := range historyHandlers() {
		ops := &historyOps{from: from}
		rec := serve(ops, "cluster_id=c1"+span)
		var got model.NodeMetricsHistoryResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s：%d", name, rec.Code)
		}
		if cpu := got.Data["cpu"]; len(cpu) != 20 || cpu[0].Value != 10 || !got.Start.Equal(from) || !got.End.Equal(from.Add(20*time.Minute)) {
			t.Errorf("%s 只给这一段的：%d 个点，%s 到 %s", name, len(cpu), got.Start, got.End)
		}
		if got.Data["memory"] == nil {
			t.Errorf("%s 没有数的给空的", name)
		}
		if len(ops.asked) != 1 || ops.asked[0]["start_time"] == nil || ops.asked[0]["since"] != "51h0m0s" {
			t.Errorf("%s 问 Station：起止照写的，另带够得着起点的 since 给旧的：%v", name, ops.asked)
		}
	}
}

func TestNodeHistory_BadSpan(t *testing.T) {
	for query, why := range map[string]string{
		"start=2030-01-01T00:00:00Z":                          "只写了一头",
		"start=2030-01-01T01:00:00Z&end=2030-01-01T00:00:00Z": "写反了",
		"start=yesterday&end=2030-01-01T00:00:00Z":            "不是时间",
		"start=2030-01-01T00:00:00Z&end=2030-02-01T00:00:00Z": "太长",
	} {
		for name, serve := range historyHandlers() {
			ops := &historyOps{}
			if rec := serve(ops, "cluster_id=c1&"+query); rec.Code != http.StatusBadRequest || len(ops.asked) > 0 || !strings.Contains(rec.Body.String(), "error") {
				t.Errorf("%s %s：%d", name, why, rec.Code)
			}
		}
	}
}

func historyHandlers() map[string]func(ObserveOps, string) *httptest.ResponseRecorder {
	call := func(serve http.HandlerFunc, query string) *httptest.ResponseRecorder {
		req, rec := httptest.NewRequest(http.MethodGet, "/x?"+query, nil), httptest.NewRecorder()
		req.SetPathValue("name", "node-1")
		req.SetPathValue("id", "m1")
		serve(rec, req)
		return rec
	}
	nas := listedMachine{&model.MachineDetail{ClusterID: "c1", Machine: model.MachineView{Name: "nas"}}}
	return map[string]func(ObserveOps, string) *httptest.ResponseRecorder{
		"节点": func(ops ObserveOps, q string) *httptest.ResponseRecorder {
			return call(NewNodeMetricsHandler(seriesQuery{}, ops, nil, nas).History, q)
		},
		"机器": func(ops ObserveOps, q string) *httptest.ResponseRecorder {
			return call(NewNodeMetricsHandler(seriesQuery{}, ops, nil, nas).MachineHistory, q)
		},
	}
}
