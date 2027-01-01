package resources

import (
	"encoding/json"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// 按名字、种类都搜得到，指到清单里的编号
func TestSearchSnapshot_Middleware(t *testing.T) {
	snap := &cluster.ClusterSnapshot{}
	if err := json.Unmarshal([]byte(`{"middleware":`+querytest.MiddlewareReport+`}`), snap); err != nil {
		t.Fatal(err)
	}
	var found []string
	searchSnapshot(snap, func(name string, h model.SearchHit) {
		if h.Kind == model.SearchMiddleware {
			found = append(found, name+" "+h.Entity.ID+" "+h.Tone)
		}
	})
	if want := []string{"cache redis/shop/cache warn", "redis redis/shop/cache warn", "main tidb/data/main ", "tidb tidb/data/main "}; !slices.Equal(found[:min(len(want), len(found))], want) {
		t.Errorf("%q", found)
	}
}
