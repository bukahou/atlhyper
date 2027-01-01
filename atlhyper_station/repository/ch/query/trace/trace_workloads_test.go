package trace

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
)

// 服务名 → Deployment 的对应：只看服务端的段、带时间窗（Agent 启动时查一次 7 天），只取标了 Deployment 的
func TestServiceWorkloadsQuery(t *testing.T) {
	q := serviceWorkloadsQuery("Timestamp >= ?")
	for _, must := range []string{"FROM otel_traces", "SpanKind = ", "Timestamp >= ?", "k8s.deployment.name", "GROUP BY ServiceName, ns, env", "'deployment.environment.name'", "argMax(" + sqlpart.K8sNamespaceExpr("") + ", Timestamp) AS k8sNs", "max(Timestamp)", "LIMIT"} {
		if !strings.Contains(q, must) {
			t.Errorf("缺少 %q:\n%s", must, q)
		}
	}
}
