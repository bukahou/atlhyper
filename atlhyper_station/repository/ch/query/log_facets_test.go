package query

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/command"
)

// facetlessClient 分布那几条查不了，别的照 kindClient
type facetlessClient struct{ kindClient }

func (c *facetlessClient) Query(ctx context.Context, query string, args ...any) (sdk.Rows, error) {
	if strings.Contains(query, "GROUP BY value") {
		return nil, errors.New("timeout")
	}
	return c.kindClient.Query(ctx, query, args...)
}

// 按服务、级别的分布没查到：正文与总数照给，说明这一块没查到，⛔ 不给成空的（像是一条都没有）
func TestQueryLogs_FacetsFailed(t *testing.T) {
	db := querytest.SqliteDB(t)
	for name, tc := range map[string]struct {
		client sdk.ClickHouseClient
		want   bool
	}{"没查到": {&facetlessClient{kindClient{db: db}}, true}, "查到了": {&kindClient{db: db}, false}} {
		res, err := NewLogQueryRepository(tc.client).QueryLogs(context.Background(), repository.LogQueryOptions{Since: time.Hour})
		if err != nil || res.Total != 7 {
			t.Fatalf("%s：正文与总数要照给：%+v %v", name, res, err)
		}
		forAI, _ := command.NarrowLogsForAI(res)
		body, err := json.Marshal(forAI)
		if err != nil {
			t.Fatal(err)
		}
		if res.FacetsFailed != tc.want || strings.Contains(string(body), `"facetsFailed":true`) != tc.want {
			t.Errorf("%s：说没查到 = %v，给 AI 的 %s", name, res.FacetsFailed, body)
		}
	}
}
