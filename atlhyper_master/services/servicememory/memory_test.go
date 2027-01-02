package servicememory

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/common/logger"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

var t0 = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

func openRepo(t *testing.T) database.TracedServiceWorkloadRepository {
	t.Helper()
	db := databasetest.Open(t)
	repo.Init(db, db.Engine.Dialect())
	return db.TracedServiceWorkloads
}

// testMemory 时钟可拨的记忆
type testMemory struct {
	*memory
	clock time.Time
}

func newTestMemory(r database.TracedServiceWorkloadRepository) *testMemory {
	m := &testMemory{memory: newMemory(r), clock: t0}
	m.now = func() time.Time { return m.clock }
	return m
}

// snapWith 快照：这些 Deployment 在 shop 命名空间里，Agent 带着这些对应
func snapWith(deployments []string, rows ...apm.ServiceWorkload) *cluster.ClusterSnapshot {
	s := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{ServiceWorkloads: rows}}
	for _, d := range deployments {
		s.Deployments = append(s.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: d}})
	}
	return s
}

func row(service, deployment string, lastSeen time.Time) apm.ServiceWorkload {
	return apm.ServiceWorkload{Namespace: "shop", Service: service, Workload: deployment, LastSeen: lastSeen}
}

// deploymentOf 快照里这个服务名对应的 Deployment；没有为空串
func deploymentOf(s *cluster.ClusterSnapshot, service string) string {
	for _, w := range s.OTel.ServiceWorkloads {
		if w.Namespace == "shop" && w.Service == service {
			return w.Workload
		}
	}
	return ""
}

// Agent 忘掉（超过 7 天没请求）后，只要 Deployment 还在，Master 记下的照样补进快照
func TestEnrich_FillsWhatAgentForgot(t *testing.T) {
	m := newTestMemory(openRepo(t))
	first := snapWith([]string{"gateway"}, row("gateway-dev", "gateway", t0))
	m.EnrichSnapshot("c1", first)
	if got := len(first.OTel.ServiceWorkloads); got != 1 {
		t.Errorf("Agent 带着的照原样：%d 行", got)
	}

	m.clock = t0.Add(8 * 24 * time.Hour)
	later := snapWith([]string{"gateway"})
	m.EnrichSnapshot("c1", later)
	if got := deploymentOf(later, "gateway-dev"); got != "gateway" {
		t.Fatalf("Agent 没带时补上记下的：%+v", later.OTel.ServiceWorkloads)
	}
	if w := later.OTel.ServiceWorkloads[0]; !w.LastSeen.Equal(t0) {
		t.Errorf("最近一次见到的时刻照记下的：%v", w.LastSeen)
	}
	// 别的集群不串
	other := snapWith([]string{"gateway"})
	m.EnrichSnapshot("c2", other)
	if len(other.OTel.ServiceWorkloads) != 0 {
		t.Errorf("别的集群不补：%+v", other.OTel.ServiceWorkloads)
	}
}

// 同一个服务名，Agent 与 Master 按「最近一次见到」取晚的：Agent 改了 Deployment 时以 Agent 为准；Agent 的旧行不覆盖记下的新行
func TestEnrich_LaterLastSeenWins(t *testing.T) {
	m := newTestMemory(openRepo(t))
	m.EnrichSnapshot("c1", snapWith([]string{"gateway", "gateway-v2"}, row("gateway-dev", "gateway", t0)))

	moved := snapWith([]string{"gateway", "gateway-v2"}, row("gateway-dev", "gateway-v2", t0.Add(time.Hour)))
	m.EnrichSnapshot("c1", moved)
	if got := deploymentOf(moved, "gateway-dev"); got != "gateway-v2" {
		t.Errorf("Agent 带的更新：%q", got)
	}
	forgot := snapWith([]string{"gateway", "gateway-v2"})
	m.EnrichSnapshot("c1", forgot)
	if got := deploymentOf(forgot, "gateway-dev"); got != "gateway-v2" {
		t.Errorf("记下的跟着换：%q", got)
	}

	stale := snapWith([]string{"gateway", "gateway-v2"}, row("gateway-dev", "gateway", t0.Add(-time.Hour)))
	m.EnrichSnapshot("c1", stale)
	if got := deploymentOf(stale, "gateway-dev"); got != "gateway-v2" {
		t.Errorf("Agent 带的比记下的旧时取记下的：%q（%+v）", got, stale.OTel.ServiceWorkloads)
	}
}

// 旧版 Agent 不带 ServiceWorkloads：从服务列表里标了 Deployment 的记（时刻按收到快照的时间）；Deployment 不在快照里的不记
func TestEnrich_LearnsFromServiceListAndOnlyExistingDeployments(t *testing.T) {
	m := newTestMemory(openRepo(t))
	s := snapWith([]string{"gateway"})
	s.OTel.APMServices = []apm.APMService{
		{Namespace: "shop", Name: "gateway-dev", Workload: "gateway"},
		{Namespace: "shop", Name: "ghost-dev", Workload: "ghost"},
		{Namespace: "shop", Name: "plain"},
	}
	m.EnrichSnapshot("c1", s)

	m.clock = t0.Add(time.Hour)
	next := snapWith([]string{"gateway", "ghost"})
	m.EnrichSnapshot("c1", next)
	if got := deploymentOf(next, "gateway-dev"); got != "gateway" {
		t.Errorf("从服务列表记下：%+v", next.OTel.ServiceWorkloads)
	}
	if w := next.OTel.ServiceWorkloads[0]; !w.LastSeen.Equal(t0) {
		t.Errorf("时刻按收到快照的时间：%v", w.LastSeen)
	}
	if got := deploymentOf(next, "ghost-dev"); got != "" {
		t.Error("当时 Deployment 不在快照里的不记")
	}
}

// Deployment 连续 10 分钟不在快照里才忘；中途回来就接着记；deployments 这一轮没采到（沿用或留空）时不判
func TestEnrich_ForgetsAfterDeploymentGone(t *testing.T) {
	r := openRepo(t)
	m := newTestMemory(r)
	m.EnrichSnapshot("c1", snapWith([]string{"gateway"}, row("gateway-dev", "gateway", t0)))
	if err := m.flush(context.Background()); err != nil {
		t.Fatal(err)
	}

	gone := func(at time.Duration) *cluster.ClusterSnapshot {
		m.clock = t0.Add(at)
		s := snapWith(nil)
		m.EnrichSnapshot("c1", s)
		return s
	}
	if s := gone(time.Minute); deploymentOf(s, "gateway-dev") != "" {
		t.Error("Deployment 不在时不补进快照")
	}
	// 回来了：重新计时
	m.clock = t0.Add(5 * time.Minute)
	back := snapWith([]string{"gateway"})
	m.EnrichSnapshot("c1", back)
	if deploymentOf(back, "gateway-dev") != "gateway" {
		t.Error("Deployment 回来后照补")
	}
	gone(6 * time.Minute)
	// 这一轮 deployments 没采到：不判
	m.clock = t0.Add(10 * time.Minute)
	staleSnap := snapWith(nil)
	staleSnap.StaleKinds = []cluster.StaleKind{{Kind: "deployments", Unavailable: true}}
	m.EnrichSnapshot("c1", staleSnap)
	if deploymentOf(staleSnap, "gateway-dev") != "gateway" {
		t.Error("deployments 没采到时不知道在不在，照补")
	}
	gone(15 * time.Minute) // 从第 6 分钟算还不到 10 分钟（中间没采到的那一轮不算回来）
	if rows, _ := r.ListAll(context.Background()); len(rows) != 1 {
		t.Fatalf("还没满 10 分钟，库里应还在：%+v", rows)
	}
	gone(16 * time.Minute)
	if err := m.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rows, _ := r.ListAll(context.Background()); len(rows) != 0 {
		t.Errorf("满 10 分钟后忘掉、库里删掉：%+v", rows)
	}
	again := snapWith([]string{"gateway"})
	m.EnrichSnapshot("c1", again)
	if deploymentOf(again, "gateway-dev") != "" {
		t.Error("忘掉后 Deployment 再出现也不凭空补（等 Agent 再带来）")
	}
}

// 写库只写有意义的变化：最近一次见到、确认的时刻在 1 小时内的往后挪不写
// 应用报来的服务名可以任意长：太长的那一条不存、留一条提醒，同一批别的照存；下一分钟不再提醒。每种数据库都一样
func TestFlush_LeavesOutTooLongServiceName(t *testing.T) {
	var lines bytes.Buffer
	logger.Init(logger.Config{Format: "json", Output: &lines})
	t.Cleanup(func() { logger.Init(logger.Config{}) })
	r := openRepo(t)
	m := newTestMemory(r)
	ctx := context.Background()
	longest, tooLong := strings.Repeat("a", apm.MaxServiceNameLen), strings.Repeat("b", apm.MaxServiceNameLen+1)
	m.EnrichSnapshot("c1", snapWith([]string{"gateway", "orders", "stock"}, row("gateway-dev", "gateway", t0), row(longest, "orders", t0), row(tooLong, "stock", t0)))
	m.envs[envKey{"c1", "shop", tooLong, "shop-dev"}] = envSeen{env: "dev", lastSeen: t0}
	m.envs[envKey{"c1", "shop", "gateway-dev", "shop-dev"}] = envSeen{env: "dev", lastSeen: t0}
	for range 2 {
		if err := m.flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := r.ListAll(ctx)
	if err != nil || len(rows) != 2 || slices.ContainsFunc(rows, func(w database.TracedServiceWorkload) bool { return w.Service == tooLong }) {
		t.Errorf("应存下别的两条：%d 条（%v）", len(rows), err)
	}
	if envs, err := r.ListKnownEnvs(ctx); err != nil || len(envs) != 1 || envs[0].Service != "gateway-dev" {
		t.Errorf("见过的环境应只存下一条：%d 条（%v）", len(envs), err)
	}
	if got := strings.Count(lines.String(), `"length":256`); got != 2 {
		t.Errorf("两张表各提醒一次，写明长度：有 %d 条\n%s", got, lines.String())
	}
	if !strings.Contains(lines.String(), `"startsWith":"`+tooLong[:40]+`"`) {
		t.Error("提醒里只写名字开头的一小段")
	}
}

// 环境名、命名空间也是库里的键，也由应用自己报：太长的同样只少那一条
func TestFlush_LeavesOutOtherTooLongNames(t *testing.T) {
	r := openRepo(t)
	m, ctx := newTestMemory(r), context.Background()
	longEnvironment, longNamespace := strings.Repeat("e", apm.MaxEnvironmentNameLen+1), strings.Repeat("n", apm.MaxServiceNameLen+1)
	m.EnrichSnapshot("c1", snapWith([]string{"gateway"}, row("gateway-dev", "gateway", t0)))
	stored := m.entries[rowKey{"c1", "shop", "gateway-dev", ""}]
	if stored == nil {
		t.Fatalf("没有认出来：%+v", m.entries)
	}
	for _, key := range []rowKey{{"c1", "shop", "gateway-dev", longEnvironment}, {"c1", longNamespace, "gateway-dev", ""}} {
		other := *stored
		m.entries[key] = &other
	}
	m.envs[envKey{"c1", "shop", "orders", "shop-dev"}] = envSeen{env: longEnvironment, lastSeen: t0}
	m.envs[envKey{"c1", "shop", "stock", "shop-dev"}] = envSeen{env: "dev", lastSeen: t0}
	if err := m.flush(ctx); err != nil {
		t.Fatal(err)
	}
	if rows, err := r.ListAll(ctx); err != nil || len(rows) != 1 || rows[0].Environment != "" || rows[0].Namespace != "shop" {
		t.Errorf("应只存下不长的那一条：%d 条（%v）", len(rows), err)
	}
	if envs, err := r.ListKnownEnvs(ctx); err != nil || len(envs) != 1 || envs[0].Service != "stock" {
		t.Errorf("见过的环境应只存下不长的那一条：%d 条（%v）", len(envs), err)
	}
}

func TestFlush_SkipsSmallTimeChanges(t *testing.T) {
	r := openRepo(t)
	m := newTestMemory(r)
	ctx := context.Background()
	m.EnrichSnapshot("c1", snapWith([]string{"gateway"}, row("gateway-dev", "gateway", t0)))
	if err := m.flush(ctx); err != nil {
		t.Fatal(err)
	}
	stored := func() database.TracedServiceWorkload {
		rows, err := r.ListAll(ctx)
		if err != nil || len(rows) != 1 {
			t.Fatalf("库里：%+v %v", rows, err)
		}
		return rows[0]
	}
	if got := stored(); got.Deployment != "gateway" || !got.LastSeen.Equal(t0) || !got.ConfirmedAt.Equal(t0) {
		t.Fatalf("第一次写：%+v", got)
	}

	m.clock = t0.Add(10 * time.Minute)
	m.EnrichSnapshot("c1", snapWith([]string{"gateway"}, row("gateway-dev", "gateway", t0.Add(10*time.Minute))))
	if err := m.flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := stored(); !got.LastSeen.Equal(t0) {
		t.Errorf("10 分钟的变化不写：%+v", got)
	}

	m.clock = t0.Add(2 * time.Hour)
	m.EnrichSnapshot("c1", snapWith([]string{"gateway"}, row("gateway-dev", "gateway", t0.Add(2*time.Hour))))
	if err := m.flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := stored(); !got.LastSeen.Equal(t0.Add(2*time.Hour)) || !got.ConfirmedAt.Equal(t0.Add(2*time.Hour)) {
		t.Errorf("超过 1 小时写：%+v", got)
	}
}

// Master 重启：启动时从库里读回，Agent 没带的照样补；超过 30 天没确认的（集群不再上报）清掉
func TestStart_LoadsBackAndPurgesAbandoned(t *testing.T) {
	r := openRepo(t)
	ctx := context.Background()
	if err := r.Upsert(ctx, []database.TracedServiceWorkload{
		{ClusterID: "c1", Namespace: "shop", Service: "gateway-dev", Deployment: "gateway", LastSeen: t0.Add(-20 * 24 * time.Hour), ConfirmedAt: t0.Add(-time.Hour)},
		{ClusterID: "gone", Namespace: "shop", Service: "x", Deployment: "x", LastSeen: t0.Add(-60 * 24 * time.Hour), ConfirmedAt: t0.Add(-31 * 24 * time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}

	m := newTestMemory(r)
	m.Start(ctx)
	defer m.Stop()
	s := snapWith([]string{"gateway"})
	m.EnrichSnapshot("c1", s)
	if got := deploymentOf(s, "gateway-dev"); got != "gateway" {
		t.Errorf("重启后读回：%+v", s.OTel.ServiceWorkloads)
	}
	if err := m.flush(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _ := r.ListAll(ctx)
	if len(rows) != 1 || rows[0].ClusterID != "c1" {
		t.Errorf("30 天没确认的清掉：%+v", rows)
	}
}

// 快照没带 OTel：不伪造 OTel，Deployment 在不在照判
func TestEnrich_SnapshotWithoutOTel(t *testing.T) {
	m := newTestMemory(openRepo(t))
	m.EnrichSnapshot("c1", snapWith([]string{"gateway"}, row("gateway-dev", "gateway", t0)))
	s := &cluster.ClusterSnapshot{}
	m.EnrichSnapshot("c1", s)
	if s.OTel != nil {
		t.Error("没带 OTel 的快照不补出一个 OTel")
	}
	m.clock = t0.Add(11 * time.Minute)
	s2 := snapWith(nil)
	m.EnrichSnapshot("c1", s2)
	if deploymentOf(s2, "gateway-dev") != "" {
		t.Error("没带 OTel 的那一轮也算 Deployment 不在，满 10 分钟就忘")
	}
}
