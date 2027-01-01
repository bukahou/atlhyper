package middlewareaccess

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/middleware"
)

var placed = &middleware.AccountPlace{Namespace: "tools", Secret: "atlhyper-middleware", Workload: "atlhyper-station"}

func lacking(kind, state string, keys ...string) *middleware.System {
	out := &middleware.System{Kind: kind}
	for _, key := range keys {
		out.Instances = append(out.Instances, middleware.Instance{State: state, AccountKey: key})
	}
	return out
}

func stepsOf(a *model.MiddlewareAccess) string {
	if a == nil {
		return "不用给"
	}
	var out []string
	for _, s := range a.Steps {
		out = append(out, string(s.Code))
	}
	if !a.Mounted {
		return "没有挂 " + strings.Join(out, " ")
	}
	return strings.Join(out, " ")
}

func TestOf_WhichSteps(t *testing.T) {
	const key = "postgresql.shop.db"
	all := "create put restart"
	reloads := *placed
	reloads.Reloads = true
	for name, c := range map[string]struct {
		kind, state string
		report      middleware.Report
		want        string
	}{
		"缺账号":             {middleware.KindPostgreSQL, middleware.StateNeedsAccount, middleware.Report{Collecting: true, Accounts: placed}, all},
		"要密码的 Redis":      {middleware.KindRedis, middleware.StateNeedsPassword, middleware.Report{Collecting: true, Accounts: placed}, all},
		"账号不对":            {middleware.KindMySQL, middleware.StateAccountRejected, middleware.Report{Collecting: true, Accounts: placed}, all},
		"写得不全":            {middleware.KindMySQL, middleware.StateAccountInvalid, middleware.Report{Collecting: true, Accounts: placed}, all},
		"只差重启":            {middleware.KindMySQL, middleware.StateNeedsRestart, middleware.Report{Collecting: true, Accounts: placed}, "restart"},
		"数据库不给看":          {middleware.KindPostgreSQL, middleware.StateRefused, middleware.Report{Collecting: true, Accounts: placed}, all},
		"Redis 的保护模式":     {middleware.KindRedis, middleware.StateRefused, middleware.Report{Collecting: true, Accounts: placed}, "不用给"},
		"好好的":             {middleware.KindPostgreSQL, middleware.StateOK, middleware.Report{Collecting: true, Accounts: placed}, "不用给"},
		"连不上的给了账号也没有用":    {middleware.KindPostgreSQL, middleware.StateUnreachable, middleware.Report{Collecting: true, Accounts: placed}, "不用给"},
		"清单没有挂那个 Secret":  {middleware.KindPostgreSQL, middleware.StateNeedsAccount, middleware.Report{Collecting: true}, "没有挂 "},
		"自动采集关着":          {middleware.KindPostgreSQL, middleware.StateNeedsAccount, middleware.Report{Accounts: placed}, "不用给"},
		"TiDB 没有要给账号的那一说": {middleware.KindTiDB, middleware.StateRefused, middleware.Report{Collecting: true, Accounts: placed}, "不用给"},
		"采集器自己会重读":        {middleware.KindPostgreSQL, middleware.StateNeedsAccount, middleware.Report{Collecting: true, Accounts: &reloads}, "create put"},
		"正等第一个数":          {middleware.KindPostgreSQL, middleware.StateAccountPending, middleware.Report{Collecting: true, Accounts: &reloads}, "不用给"},
	} {
		if got := stepsOf(Of(lacking(c.kind, c.state, key), &c.report)); got != c.want {
			t.Errorf("%s：%q，要 %q", name, got, c.want)
		}
	}
}

func TestOf_ReadyToPaste(t *testing.T) {
	report := &middleware.Report{Collecting: true, Accounts: placed}
	got := Of(lacking(middleware.KindRedis, middleware.StateNeedsPassword, "redis.shop.cache-master", "redis.shop.cache-replicas", "redis.shop.cache-replicas"), report)
	want := `kubectl create secret generic atlhyper-middleware -n tools \
  --from-literal='redis.shop.cache-master.username=atlhyper' \
  --from-literal='redis.shop.cache-master.password=CHANGE_ME' \
  --from-literal='redis.shop.cache-replicas.username=atlhyper' \
  --from-literal='redis.shop.cache-replicas.password=CHANGE_ME' \
  --dry-run=client -o yaml | kubectl apply --server-side --field-manager=redis.shop.cache-master -f -`
	if got.Steps[1].Text != want || len(got.Keys) != 2 || got.Placeholder != "CHANGE_ME" {
		t.Errorf("放进 Secret 的命令：\n%s\n%+v", got.Steps[1].Text, got)
	}
	if want := "--from-literal='redis.shop.cache-master.tls=true' --from-literal='redis.shop.cache-replicas.tls=true'"; got.Encrypted != want {
		t.Errorf("加密的连接要多加的：%s", got.Encrypted)
	}
	if text := got.Steps[2].Text; text != "kubectl rollout restart statefulset/atlhyper-station -n tools" {
		t.Errorf("重启的命令：%s", text)
	}
	maria := lacking(middleware.KindMySQL, middleware.StateNeedsAccount, "mysql.shop.db")
	if text := Of(maria, report).Steps[0].Text; !strings.Contains(text, "REPLICATION CLIENT") {
		t.Errorf("MySQL 的语句：%s", text)
	}
	maria.Instances[0].MariaDB = true
	if text := Of(maria, report).Steps[0].Text; !strings.Contains(text, "REPLICA MONITOR") {
		t.Errorf("MariaDB 的语句：%s", text)
	}
}

// 名字里有命令行认的字符的不往命令里写
func TestOf_NothingButNamesInCommands(t *testing.T) {
	report := &middleware.Report{Collecting: true, Accounts: placed}
	for _, key := range []string{"postgresql.shop.db'; echo x", "postgresql.shop.$(id)", ""} {
		if got := Of(lacking(middleware.KindPostgreSQL, middleware.StateNeedsAccount, key), report); len(got.Steps) != 0 || len(got.Keys) != 0 {
			t.Errorf("%q：%+v", key, got)
		}
	}
	report.Accounts = &middleware.AccountPlace{Namespace: "tools;id", Secret: "atlhyper-middleware", Workload: "atlhyper-station"}
	if got := Of(lacking(middleware.KindPostgreSQL, middleware.StateNeedsAccount, "postgresql.shop.db"), report); len(got.Steps) != 0 {
		t.Errorf("命名空间：%+v", got.Steps)
	}
	long := lacking(middleware.KindPostgreSQL, middleware.StateNeedsAccount, "postgresql."+strings.Repeat("n", 63)+"."+strings.Repeat("d", 63))
	report.Accounts = placed
	_, manager, _ := strings.Cut(Of(long, report).Steps[1].Text, "--field-manager=")
	if manager, _, _ = strings.Cut(manager, " "); len(manager) != maxFieldManager {
		t.Errorf("--field-manager 有 %d 个字符", len(manager))
	}
}
