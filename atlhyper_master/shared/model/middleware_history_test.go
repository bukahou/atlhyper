package model

import (
	"encoding/json"
	"flag"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/goldenfile"
	"AtlHyper/model/metrics"
	"AtlHyper/model/middleware"
)

var updateMiddlewareCurves = flag.Bool("update-middleware-curves", false, "按现在的代码重写 testdata/middleware_curves.json")

// 一套的曲线给页面的样子。页面拿同一份文件核对画哪几张图、哪几样收成一句
// （atlhyper_web/src/ui/middleware/curves.test.ts）
func TestMiddlewareCurvesOf_ForPage(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	curve := func(pod, key string, values ...float64) middleware.Curve {
		c := middleware.Curve{Pod: pod, Key: key, Points: []metrics.Point{}}
		for i, v := range values {
			c.Points = append(c.Points, metrics.Point{Timestamp: at.Add(time.Duration(i) * time.Minute), Value: v})
		}
		return c
	}
	tidb := []MiddlewareInstance{{Pod: "sql-0", Role: middleware.RoleTiDB}, {Pod: "sql-1", Role: middleware.RoleTiDB}, {Pod: "kv-0", Role: middleware.RoleTiKV}}
	redis := []MiddlewareInstance{{Pod: "cache-0", Role: middleware.RoleRedis}, {Pod: "cache-0", Role: middleware.RoleSentinel}, {Pod: "cache-1", Role: middleware.RoleRedis}}
	cases := []struct {
		name      string
		instances []MiddlewareInstance
		curves    []middleware.Curve
	}{
		{"几个实例都没有失败", tidb, []middleware.Curve{curve("", middleware.CurveStorage, 5, 6), curve("sql-0", middleware.CurveFailedPct, 0, 0), curve("sql-1", middleware.CurveFailedPct, 0, 0), curve("sql-0", middleware.CurveMemory, 1, 2), curve("kv-0", middleware.CurveMemory, 3, 3)}},
		{"有一个实例失败过", tidb, []middleware.Curve{curve("sql-0", middleware.CurveFailedPct, 0, 0), curve("sql-1", middleware.CurveFailedPct, 0, 0.4)}},
		{"一种角色有失败、另一种没有", tidb, []middleware.Curve{curve("sql-0", middleware.CurveFailedPct, 0, 0.4), curve("kv-0", middleware.CurveFailedPct, 0, 0)}},
		{"没有淘汰；连接、命令是 0 照画", redis, []middleware.Curve{curve("cache-0", middleware.CurveEvicted, 0, 0), curve("cache-1", middleware.CurveEvicted, 0, 0), curve("cache-0", middleware.CurveConnections, 0, 0), curve("cache-0", middleware.CurveCommands, 0, 0)}},
		{"只有一个点的画不出来，不算数", redis, []middleware.Curve{curve("cache-0", middleware.CurveEvicted, 0, 0), curve("cache-1", middleware.CurveEvicted, 7)}},
		{"都只有一个点", redis, []middleware.Curve{curve("cache-0", middleware.CurveEvicted, 0), curve("cache-1", middleware.CurveEvicted)}},
	}
	var got strings.Builder
	got.WriteString("{\n")
	for i, c := range cases {
		got.WriteString(`"` + c.name + "\": [\n")
		out := MiddlewareCurvesOf(c.instances, c.curves)
		for j, one := range out {
			line, err := json.Marshal(one)
			if err != nil {
				t.Fatal(err)
			}
			got.Write(line)
			got.WriteString(map[bool]string{true: "\n", false: ",\n"}[j == len(out)-1])
		}
		got.WriteString(map[bool]string{true: "]\n", false: "],\n"}[i == len(cases)-1])
	}
	got.WriteString("}\n")
	goldenfile.Check(t, "testdata/middleware_curves.json", got.String(), *updateMiddlewareCurves, "go test -run TestMiddlewareCurvesOf_ForPage -update-middleware-curves .")
}
