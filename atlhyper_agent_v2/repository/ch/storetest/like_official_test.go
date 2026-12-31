//go:build realstore

package storetest

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
)

// inStore 用 ClickHouse 容器里自带的客户端查，原样给出
func inStore(t testing.TB, query string) string {
	t.Helper()
	out, err := exec.Command("docker", "exec", "atlhyper-storetest-clickhouse", "clickhouse-client", "--query", query).CombinedOutput()
	if err != nil {
		t.Fatalf("%s：%v\n%s", query, err, out)
	}
	return strings.TrimSpace(string(out))
}

// changing 抓来的那些行里，每抓一次都不一样的几列
var changing = []string{"TimeUnix", "StartTimeUnix", "Value", "Count", "Sum", "BucketCounts", "Min", "Max"}

// stored 一个库里的样子：建表的语句；送进去的每一行原样；抓来的（时刻在 sent 之后）去掉每次都变的几列、只看有哪几种
func stored(t testing.TB, database string, sent time.Time) (tables, rows map[string]bool, scraped map[string]bool) {
	t.Helper()
	tables, rows, scraped = map[string]bool{}, map[string]bool{}, map[string]bool{}
	for name := range strings.FieldsSeq(inStore(t, "SELECT name FROM system.tables WHERE database = '"+database+"'")) {
		create := inStore(t, "SELECT create_table_query FROM system.tables WHERE database = '"+database+"' AND name = '"+name+"'")
		tables[strings.ReplaceAll(create, database, "<库>")] = true
		if strings.Contains(name, "_trace_id_ts") { // 每写一批各算各的，分成几批就有几行
			continue
		}
		seen := map[string]int{}
		for line := range strings.Lines(inStore(t, "SELECT * FROM "+database+"."+name+" FORMAT JSONEachRow")) {
			var row map[string]any
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				t.Fatal(err)
			}
			into, exact := rows, true
			if at, ok := row["TimeUnix"].(string); ok && at > sent.UTC().Format("2006-01-02 15:04:05.000000000") {
				into, exact = scraped, false
				for _, column := range changing {
					delete(row, column)
				}
			}
			text, _ := json.Marshal(row)
			key := name + " " + string(text)
			if exact { // 几行一模一样时，有几行也要对得上
				seen[key]++
				key = fmt.Sprintf("%s（第 %d 行）", key, seen[key])
			}
			into[key] = true
		}
	}
	return tables, rows, scraped
}

// TestCollectorStoresLikeOfficial 同一份输入先后交给官方的镜像与编在 Station 里的，写进两个库：
// 建的表一样，送进去的链路、日志、指标每一行一样，抓来的有哪几种、带哪些标签也一样
func TestCollectorStoresLikeOfficial(t *testing.T) {
	runContainer(t, "clickhouse", chartImages(t).Station.ClickHouse.Image)
	waitFor(t, "ClickHouse 没有起来", 90*time.Second, answers("http://127.0.0.1:8123/ping"))
	fakes := newFakes()
	targets := serveFakes(t, fakes)
	fakes[query.IngressJobNginx].add(traffic{nginxLabels("web-a", "GET", "/", "200"), 60, .02}, traffic{nginxLabels("web-a", "POST", "/api", "500"), 10, .4})
	fakes[query.IngressJobTraefik].add(traffic{traefikLabels("GET", "200"), 80, .05}, traffic{traefikLabels("POST", "502"), 20, .05})
	fakes[query.IngressJobCilium].add(traffic{envoyLabels("public", "8080", "2"), 50, .03}, traffic{envoyLabels("public", "9090", "5"), 5, .03})
	sent := time.Now()

	const official, ours = "byofficial", "byours"
	feed := func(t *testing.T) {
		waitCollector(t)
		sendTraces(t, sent)
		sendLogs(t, sent)
		sendMetrics(t, sent)
		sendProbes(t, sent)
		sendMachines(t, sent)
		sendMachineApps(t, sent)
		sendMiddleware(t, sent)
	}
	collected := func(t *testing.T, database string) {
		// 每分钟抓一次自己。头一次抓的时候，抓入口的、抓自己的都还没有收过，它们的那几行第二次才有
		waitFor(t, database+" 里采集器自己的指标不齐", 4*time.Minute, func() bool {
			return inStore(t, "SELECT count(DISTINCT Attributes['receiver']) FROM "+database+".otel_metrics_sum WHERE MetricName LIKE 'otelcol_receiver_%' AND Attributes['receiver'] IN ('prometheus/ingress', 'prometheus/self')") == "2"
		})
		time.Sleep(20 * time.Second) // 指标最多攒 15 秒
	}
	t.Run("官方的", func(t *testing.T) {
		startOfficial(t, "station", withoutCluster(t, stationParams(official), targets))
		feed(t)
		collected(t, official)
	})
	tables, rows, scraped := stored(t, official, sent)
	startEmbedded(t, withoutCluster(t, stationParams(ours), targets))
	feed(t)
	collected(t, ours)

	var differences []string
	for range 12 { // 抓来的分几次才齐
		gotTables, gotRows, gotScraped := stored(t, ours, sent)
		differences = slices.Concat(
			differ("表", tables, gotTables), differ("送进去的", rows, gotRows), differ("抓来的", scraped, gotScraped))
		if len(differences) == 0 {
			break
		}
		time.Sleep(10 * time.Second)
	}
	t.Logf("比了 %d 张表、%d 行送进去的、%d 种抓来的", len(tables), len(rows), len(scraped))
	if len(tables) < 8 || len(rows) < 100 || len(scraped) < 20 {
		t.Error("比的太少了，多半没有送到")
	}
	for _, one := range differences[:min(40, len(differences))] {
		t.Error(one)
	}
}

func differ(what string, want, got map[string]bool) (out []string) {
	for _, line := range notIn(want, got) {
		out = append(out, what+"，只有官方的有："+line)
	}
	for _, line := range notIn(got, want) {
		out = append(out, what+"，只有编进来的有："+line)
	}
	return out
}
