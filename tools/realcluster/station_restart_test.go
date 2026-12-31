//go:build realcluster

package realcluster

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository/ch/memorytables"
)

const stationPods = "app.kubernetes.io/component=station"

func stationPod(t *testing.T) string {
	t.Helper()
	return kubectl(t, "get", "pod", "--namespace", "atlhyper", "--selector", stationPods, "--output", "jsonpath={.items[0].metadata.name}")
}

// askStoreText 在 Station 自带的 ClickHouse 里查，原样给出它说的
func askStoreText(t *testing.T, query string) string {
	t.Helper()
	return kubectl(t, "exec", "--namespace", "atlhyper", stationPod(t), "--container", "clickhouse", "--", "clickhouse-client", "--database", "atlhyper", "--query", query)
}

// askStore 查一个数
func askStore(t *testing.T, query string) int {
	t.Helper()
	out := askStoreText(t, query)
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("%q：%v", out, err)
	}
	return n
}

// stationRestart 正常重启 Station 的 Pod：重启之前收到的一条不少。新到的先在 ClickHouse 的内存里，
// ClickHouse 停之前要先落完（安装包的 files/clickhouse-before-stop.sh）
func stationRestart(t *testing.T) {
	held := memorytables.HeldRowsQuery
	eventually(t, 2*time.Minute, func() error {
		if askStore(t, held) < 100 {
			return fmt.Errorf("内存里没有数据，重启了也看不出什么")
		}
		return nil
	})
	counts := map[string]int{}
	cut := time.Now().Unix()
	for table, column := range map[string]string{"otel_metrics_gauge": "TimeUnix", "otel_metrics_sum": "TimeUnix", "otel_traces": "Timestamp"} {
		query := fmt.Sprintf("SELECT count() FROM %s WHERE %s <= fromUnixTimestamp(%d)", table, column, cut)
		counts[query] = askStore(t, query)
	}
	inMemory := askStore(t, held)
	stopping := time.Now()
	kubectl(t, "delete", "pod", "--namespace", "atlhyper", "--selector", stationPods, "--wait=true")
	stopped := time.Since(stopping)
	if stopped > 35*time.Second { // 停前钩子等满了才放弃：没有认出采集器已经退了
		t.Errorf("停下来用了 %s", stopped.Round(time.Second))
	}
	kubectl(t, "wait", "pod", "--namespace", "atlhyper", "--selector", stationPods, "--for=condition=Ready", "--timeout=5m")
	t.Logf("重启之前内存里有 %d 行，停下来用了 %s", inMemory, stopped.Round(time.Second))
	if failed := kubectl(t, "get", "events", "--namespace", "atlhyper", "--field-selector", "reason=FailedPreStopHook", "--output", "jsonpath={.items[*].message}"); failed != "" {
		t.Errorf("停前钩子没有做完：%s", failed)
	}
	for query, before := range counts {
		if after := askStore(t, query); before == 0 || after < before {
			t.Errorf("重启之前 %d，之后 %d：%s", before, after, query)
		}
	}
}
