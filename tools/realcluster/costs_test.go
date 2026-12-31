//go:build realcluster

package realcluster

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// logCosts 把各个容器现在用了多少、镜像多大写进日志：不判对错，留着比较新旧两种装法
func logCosts(t *testing.T) {
	t.Helper()
	node := strings.TrimPrefix(kubectl(t, "get", "node", "--output", "name"), "node/")
	var summary struct {
		Pods []struct {
			PodRef     struct{ Name, Namespace string }
			Containers []struct {
				Name      string
				StartTime time.Time
				CPU       struct{ UsageCoreNanoSeconds uint64 }
				Memory    struct{ WorkingSetBytes, RSSBytes, UsageBytes uint64 }
			}
		}
	}
	if err := json.Unmarshal([]byte(kubectl(t, "get", "--raw", "/api/v1/nodes/"+node+"/proxy/stats/summary")), &summary); err != nil {
		t.Errorf("各容器用了多少：%v", err)
	}
	for _, pod := range summary.Pods {
		if pod.PodRef.Namespace != "atlhyper" {
			continue
		}
		for _, c := range pod.Containers {
			t.Logf("用量 %s/%s：工作集 %d MiB，自己占的 %d MiB，连文件缓存 %d MiB；跑了 %s，用了 CPU %.1f 秒", pod.PodRef.Name, c.Name,
				c.Memory.WorkingSetBytes>>20, c.Memory.RSSBytes>>20, c.Memory.UsageBytes>>20, time.Since(c.StartTime).Round(time.Second), float64(c.CPU.UsageCoreNanoSeconds)/1e9)
		}
	}
	t.Logf("镜像（展开后的字节数）：\n%s", kubectl(t, "get", "node", "--output", `go-template={{range .items}}{{range .status.images}}{{index .names 0}} {{.sizeBytes}}{{"\n"}}{{end}}{{end}}`))
}
