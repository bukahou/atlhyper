package query

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
)

// 大模型调用按环境分：每次调用带环境（与链路同一个取法），给了环境时只要这个环境的（空串 = 没报环境的）；
// 不给时与以前一样不加条件；每天的用量按环境分行
func TestBuildGenAICallsQuery_Env(t *testing.T) {
	q, args := buildGenAICallsQuery(repository.GenAIQueryOptions{Service: "assistant", Since: time.Hour})
	if !strings.Contains(q, sqlpart.EnvExpr("")+" AS env") || !strings.Contains(q, "any(env) AS environment") {
		t.Errorf("每次调用带环境：\n%s", q)
	}
	if strings.Contains(q, "environment = ?") {
		t.Errorf("不给环境：不加条件：\n%s", q)
	}
	dev := "dev"
	q2, args2 := buildGenAICallsQuery(repository.GenAIQueryOptions{Service: "assistant", Env: &dev, Since: time.Hour})
	if !strings.Contains(q2, "environment = ?") || len(args2) != len(args)+1 || args2[len(args2)-1] != "dev" {
		t.Errorf("给了环境：%v\n%s", args2, q2)
	}
	if !strings.Contains(q2, "Timestamp >= now() - INTERVAL") {
		t.Errorf("带时间范围：\n%s", q2)
	}
	daily, _ := buildGenAIDailyQuery(repository.GenAIQueryOptions{Since: 7 * 24 * time.Hour})
	if !strings.Contains(daily, "GROUP BY day, ServiceName, namespace, environment, agentName, entry") || !strings.Contains(daily, "LIMIT ") {
		t.Errorf("每天的用量按环境分行：\n%s", daily)
	}
	if spans := buildGenAICallSpansQuery(false); !strings.Contains(spans, sqlpart.EnvExpr("")+" AS env") || !strings.Contains(spans, "LIMIT ") {
		t.Errorf("一次调用的每一段带环境：\n%s", spans)
	}
}
