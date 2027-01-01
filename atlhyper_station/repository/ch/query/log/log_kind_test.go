package log

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/sdk"
)

// kindClient 记下发出去的每条查询；数条数的给 7（数容器日志的给 42），其余给空结果
type kindClient struct {
	sdk.ClickHouseClient
	db   *sql.DB
	mu   sync.Mutex
	sent []sentQuery
}

type sentQuery struct {
	text string
	args []any
}

func (c *kindClient) record(query string, args []any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, sentQuery{query, args})
}

func (c *kindClient) Query(ctx context.Context, query string, args ...any) (sdk.Rows, error) {
	c.record(query, args)
	return c.db.QueryContext(ctx, `SELECT 1 WHERE 0`)
}

func (c *kindClient) QueryRow(ctx context.Context, query string, args ...any) sdk.Row {
	c.record(query, args)
	n := 7
	if strings.Contains(query, "ServiceName = ''") {
		n = 42
	}
	return c.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %d`, n))
}

// containerCount 数容器日志的那一条；没有时测试失败
func (c *kindClient) containerCount(t *testing.T) sentQuery {
	t.Helper()
	i := slices.IndexFunc(c.sent, func(q sentQuery) bool { return strings.Contains(q.text, "ServiceName = ''") })
	if i < 0 {
		t.Fatalf("没有数容器日志有几条：%+v", c.sent)
	}
	return c.sent[i]
}

// 只要容器输出：列表、总数、柱图都只取没有服务名的（分布那几条说的是整段时间，不跟着筛）
func TestQuery_ContainerOnly(t *testing.T) {
	client := &kindClient{db: querytest.SqliteDB(t)}
	repo := NewLogQueryRepository(client)
	if _, err := repo.QueryLogs(context.Background(), repository.LogQueryOptions{ContainerOnly: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.QueryHistogram(context.Background(), repository.LogQueryOptions{ContainerOnly: true}); err != nil {
		t.Fatal(err)
	}
	for _, q := range client.sent {
		if strings.Contains(q.text, "FROM otel_logs") && !strings.Contains(q.text, "AS value") && !strings.Contains(q.text, "ServiceName = ''") {
			t.Errorf("没有只取容器输出：\n%s", q.text)
		}
	}
	if len(client.sent) == 0 {
		t.Error("没有发出查询")
	}
}

// 只要应用日志：列表与总数都在查询条件里排除没有服务名的（⛔ 不是查出来再删）；另给同样条件下没给的容器日志有几条，
// 这个数不看关键词（看了就能逐个试出容器日志的正文里有没有某个词）
func TestQueryLogs_AppOnly(t *testing.T) {
	client := &kindClient{db: querytest.SqliteDB(t)}
	res, err := NewLogQueryRepository(client).QueryLogs(context.Background(), repository.LogQueryOptions{Query: "password", Namespace: "shop", Level: "error", AppOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 7 || res.ContainerLogs == nil || *res.ContainerLogs != 42 {
		t.Errorf("总数 %d、没给的容器日志 %v", res.Total, res.ContainerLogs)
	}
	searched := 0
	for _, q := range client.sent {
		if strings.Contains(q.text, "Body LIKE") {
			searched++
			if !strings.Contains(q.text, "ServiceName != ''") {
				t.Errorf("按关键词查的都要排除容器日志：\n%s", q.text)
			}
		}
	}
	if searched != 2 {
		t.Errorf("列表与总数各一条，得到 %d", searched)
	}
	count := client.containerCount(t)
	if strings.Contains(count.text, "Body") || slices.Contains(count.args, any("%password%")) {
		t.Errorf("容器日志的条数不看关键词：%s %v", count.text, count.args)
	}
	if !strings.Contains(count.text, "SeverityText IN (") || !slices.Contains(count.args, any("shop")) || !strings.Contains(count.text, "Timestamp >=") {
		t.Errorf("容器日志的条数按同样的时间段与其余筛选：%s %v", count.text, count.args)
	}
}

// 两类都要（与旧版 Master 不带这一项时）：与以前一样，不另数
func TestQueryLogs_AllKinds(t *testing.T) {
	client := &kindClient{db: querytest.SqliteDB(t)}
	res, err := NewLogQueryRepository(client).QueryLogs(context.Background(), repository.LogQueryOptions{Query: "password"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ContainerLogs != nil {
		t.Errorf("没限定时不给：%v", *res.ContainerLogs)
	}
	for _, q := range client.sent {
		if strings.Contains(q.text, "ServiceName !=") || strings.Contains(q.text, "ServiceName = ''") {
			t.Errorf("没限定时不加条件：\n%s", q.text)
		}
	}
}

// 柱图、旁边的分布与列表同一个条件，也给没算进来的容器日志有几条；按服务或按链路筛的里面本来就没有容器日志：不查，给 0
func TestQueryHistogram_AppOnly(t *testing.T) {
	client := &kindClient{db: querytest.SqliteDB(t)}
	repo := NewLogQueryRepository(client)
	res, err := repo.QueryHistogram(context.Background(), repository.LogQueryOptions{Query: "password", AppOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.ContainerLogs == nil || *res.ContainerLogs != 42 {
		t.Errorf("没算进来的容器日志：%v", res.ContainerLogs)
	}
	count := client.containerCount(t)
	if strings.Contains(count.text, "Body") {
		t.Errorf("不看关键词：\n%s", count.text)
	}
	for _, q := range client.sent {
		if q.text != count.text && !strings.Contains(q.text, "ServiceName != ''") {
			t.Errorf("柱图与分布都要排除容器日志：\n%s", q.text)
		}
	}

	client.sent = nil
	res, err = repo.QueryHistogram(context.Background(), repository.LogQueryOptions{Service: "checkout", AppOnly: true})
	if err != nil || res.ContainerLogs == nil || *res.ContainerLogs != 0 {
		t.Fatalf("按服务筛：%v %v", res, err)
	}
	if slices.ContainsFunc(client.sent, func(q sentQuery) bool { return strings.Contains(q.text, "ServiceName = ''") }) {
		t.Errorf("按服务筛时不必再查一次：%+v", client.sent)
	}
}

// 读日志正文或日志属性的 SQL 只许在这几个文件里（读的是什么、为什么不会带出容器日志写在旁边）。
// 别处要读，先想清楚没有 Pod 日志权限的人会不会因此看到容器日志
func TestLogTextIsReadOnlyHere(t *testing.T) {
	allowed := map[string]string{
		"log/log.go":                        "日志列表：按 LogQueryOptions.AppOnly 排除容器日志",
		"trace/trace_errors.go":             "一条链路里带异常的日志：只取应用日志",
		"trace/trace_error_groups_scope.go": "出错的那一段里带异常的日志：只取带 SpanId 的，容器日志没有",
		"check/conformance_sql.go":          "各服务的日志条数（按服务名查），只看有没有某个属性键，不取内容",
	}
	from := regexp.MustCompile(`FROM otel_logs`)
	text := regexp.MustCompile(`\bBody\b|LogAttributes`)
	seen := map[string]bool{}
	for f, src := range querytest.QuerySources(t) {
		if !from.MatchString(src) || !text.MatchString(src) {
			continue
		}
		seen[f] = true
		if allowed[f] == "" {
			t.Errorf("%s 读了日志正文或属性：没有 Pod 日志权限的人不该经它看到容器日志，确认之后登记在这里", f)
		}
	}
	for f := range allowed {
		if !seen[f] {
			t.Errorf("%s 已经不读日志正文了，从名单里去掉", f)
		}
	}
}

// 翻一页日志只查正文与总数：没人读的不查
func TestQueryLogs_OnlyWhatIsRead(t *testing.T) {
	c := &kindClient{db: querytest.SqliteDB(t)}
	res, err := NewLogQueryRepository(c).QueryLogs(context.Background(), repository.LogQueryOptions{Since: time.Hour})
	if err != nil || res.Total != 7 {
		t.Fatalf("%+v %v", res, err)
	}
	if len(c.sent) != 2 {
		t.Errorf("发了 %d 条查询：%+v", len(c.sent), c.sent)
	}
}
