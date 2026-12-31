package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/middleware"
)

const fakePassword = "not-a-real-password"

// fakeDatabases 密码对了才答
type fakeDatabases map[string]middleware.DatabaseAnswer

func (f fakeDatabases) AskDatabase(_ context.Context, address string, a middleware.Account) middleware.DatabaseAnswer {
	if a.Username != "atlhyper" || string(a.Password) != fakePassword {
		return middleware.DatabaseAnswer{State: middleware.StateAccountRejected}
	}
	return f[address]
}

func put(t *testing.T, dir string, values map[string]string) {
	t.Helper()
	for key, value := range values {
		if err := os.WriteFile(filepath.Join(dir, key), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func account(key, password string) map[string]string {
	return map[string]string{key + ".username": "atlhyper", key + ".password": password}
}

func stateOf(r *middleware.Report, id string) string {
	for _, s := range r.Systems {
		if s.ID == id {
			return s.State + "|" + s.Instances[0].AccountKey + "|" + s.Instances[0].AccountProblem
		}
	}
	return "没有这一套"
}

func TestLook_Accounts(t *testing.T) {
	number, truth := func(v float64) *float64 { return &v }, true
	postgres := pod("db-0", "db", "postgres:17.2", "10.0.0.1", "", 5432, nil)
	databases := fakeDatabases{"10.0.0.1:5432": {State: "ok", Version: "17.2", Primary: &truth, MaxConnections: 100}}
	size := func(database string, bytes float64) middleware.Sample {
		return gauge(middleware.MetricPostgresSize, database, bytes)
	}
	numbers := fakeNumbers{samples: map[middleware.PodRef][]middleware.Sample{ref("db-0"): {
		size("orders", 100), size("postgres", 20), gauge(middleware.MetricPostgresBackends, "orders", 12),
		counter(middleware.MetricPostgresBlocksHit, "orders", 90), counter(middleware.MetricPostgresBlocksRead, "orders", 10),
	}}}
	const key = "postgresql.shop.db"
	for name, tc := range map[string]struct {
		atStart, later map[string]string
		numbers        fakeNumbers
		want           string
	}{
		"没有给":           {nil, nil, fakeNumbers{}, "needs_account|" + key + "|"},
		"给了、数来了":        {account(key, fakePassword), nil, numbers, "ok||"},
		"给了、还没有数":       {account(key, fakePassword), nil, fakeNumbers{}, "no_data||"},
		"密码不对":          {account(key, "wrong"), nil, fakeNumbers{}, "account_rejected|" + key + "|"},
		"还是占位的密码":       {account(key, middleware.PlaceholderPassword), nil, fakeNumbers{}, "account_invalid|" + key + "|placeholder"},
		"起来之后才放好":       {nil, account(key, fakePassword), fakeNumbers{}, "needs_restart|" + key + "|"},
		"起来之后才放好、密码又不对": {nil, account(key, "wrong"), fakeNumbers{}, "account_rejected|" + key + "|"},
	} {
		dir := t.TempDir()
		put(t, dir, tc.atStart)
		w := NewWatcher(tc.numbers, fakeRedis{}, databases, AccountsAt{Dir: dir, Namespace: "tools", PodName: "atlhyper-station-0"}, true)
		w.now = func() time.Time { return testNow }
		put(t, dir, tc.later)
		r := w.Look(context.Background(), []cluster.Pod{postgres})
		if got := stateOf(r, "postgresql/shop/db"); got != tc.want {
			t.Errorf("%s：%s，应当是 %s", name, got, tc.want)
		}
		if want := (&middleware.AccountPlace{Namespace: "tools", Secret: "atlhyper-middleware", Workload: "atlhyper-station"}); !reflect.DeepEqual(r.Accounts, want) {
			t.Errorf("%s：账号放在 %+v", name, r.Accounts)
		}
		if tc.want == "ok||" {
			want := &middleware.DatabaseReading{Primary: &truth, MaxConnections: number(100), SizeBytes: number(120), HitPct: number(90)}
			if one := r.Systems[0].Instances[0]; !reflect.DeepEqual(one.Database, want) || *one.Connections != 12 {
				t.Errorf("数是 %+v", one.Database)
			}
		}
	}
	// 清单没有换：没有地方放，照旧写缺账号
	if r := look(numbers, fakeRedis{}, true, postgres); r.Accounts != nil || r.Systems[0].State != "needs_account" {
		t.Errorf("没有挂 Secret 的：%+v", r)
	}
}

// 采集器自己会重读的：没有「要重启」。刚换的说正等第一个数，等久了还没有才说没有数；换的那一刻就看，不等满一分钟
func TestLook_CollectorReloadsByItself(t *testing.T) {
	const key = "postgresql.shop.db"
	dir := t.TempDir()
	database := pod("db-0", "db", "docker.io/library/postgres:17.2", "10.0.0.1", "", 5432, nil)
	w := NewWatcher(fakeNumbers{}, fakeRedis{}, fakeDatabases{"10.0.0.1:5432": {State: middleware.StateOK}}, AccountsAt{Dir: dir, Reloads: true}, true)
	at := testNow
	w.now = func() time.Time { return at }
	look := func(after time.Duration) string {
		at = at.Add(after)
		before := w.Latest()
		w.Observe([]cluster.Pod{database})
		for range 200 {
			if r := w.Latest(); r != before {
				if !r.Accounts.Reloads {
					t.Error("没有说采集器自己会重读")
				}
				return stateOf(r, "postgresql/shop/db")
			}
			time.Sleep(time.Millisecond)
		}
		return "没有看"
	}
	if got := look(time.Minute); got != "needs_account|"+key+"|" {
		t.Fatalf("没有给：%s", got)
	}
	if got := look(5 * time.Second); got != "没有看" {
		t.Errorf("没有换过，5 秒之后又看了一遍：%s", got)
	}
	put(t, dir, account(key, fakePassword))
	for i, step := range []struct {
		after time.Duration
		want  string
	}{{time.Second, "account_pending||"}, {5 * time.Second, "没有看"}, {10 * time.Second, "account_pending||"}, {2 * time.Minute, "no_data||"}, {15 * time.Second, "没有看"}} {
		if got := look(step.after); got != step.want {
			t.Errorf("放好之后第 %d 次：%s，应当是 %s", i+1, got, step.want)
		}
	}
	if err := os.Remove(filepath.Join(dir, key+".password")); err != nil {
		t.Fatal(err)
	}
	if got := look(time.Second); !strings.HasPrefix(got, "account_invalid|") {
		t.Errorf("少了密码：%s", got)
	}
}

// 落后得多的连着多久：中间跟上过、问不到的从头算
func TestLook_HowLongBehind(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, account("mysql.shop.db", fakePassword))
	databases := fakeDatabases{}
	w := NewWatcher(fakeNumbers{}, fakeRedis{}, databases, AccountsAt{Dir: dir}, true)
	replica := pod("db-1", "db", "docker.io/library/mariadb:11.4", "10.0.0.2", "", 3306, nil)
	at := testNow
	w.now = func() time.Time { return at }
	for i, step := range []struct {
		lag  int64 // 负的是没有问到
		want string
	}{{59, "没有"}, {60, "0"}, {300, "60"}, {61, "120"}, {5, "没有"}, {90, "0"}, {-1, "没有"}, {90, "0"}} {
		answer := middleware.DatabaseAnswer{State: middleware.StateOK, Replication: &middleware.Replication{LinkUp: true, LagSeconds: &step.lag}}
		if step.lag < 0 {
			answer = middleware.DatabaseAnswer{State: middleware.StateUnreachable}
		}
		databases["10.0.0.2:3306"] = answer
		one := w.Look(context.Background(), []cluster.Pod{replica}).Systems[0].Instances[0]
		got := "没有"
		if one.Database != nil && one.Database.Replication.BehindFor != nil {
			got = strconv.FormatInt(*one.Database.Replication.BehindFor, 10)
		}
		if got != step.want || !one.MariaDB {
			t.Errorf("第 %d 次落后 %d 秒：连着 %s 秒，应当是 %s；是 MariaDB %v", i, step.lag, got, step.want, one.MariaDB)
		}
		at = at.Add(time.Minute)
	}
}

// 写错了命名空间或名字的说得出是哪一个；认不出是哪一套的只说有几项
func TestLook_AccountsThatMatchNothing(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, account("postgresql.shpo.db", fakePassword))
	put(t, dir, map[string]string{"redis.shop.cache.password": fakePassword, "pasted-by-mistake": "x"})
	w := NewWatcher(fakeNumbers{}, fakeRedis{"10.0.0.2:6379": {State: "ok"}}, fakeDatabases{}, AccountsAt{Dir: dir}, true)
	r := w.Look(context.Background(), []cluster.Pod{pod("cache-0", "cache", "redis:8", "10.0.0.2", "", 6379, nil)})
	if got := strings.Join(r.Accounts.Unmatched, ","); got != "postgresql.shpo.db" || r.Accounts.Unrecognized != 1 {
		t.Errorf("没有对上的是 %q，认不出的 %d 项", got, r.Accounts.Unrecognized)
	}
}

// 用户名、密码都不出 Station：快照与日志里都没有
func TestLook_NeverTellsTheAccount(t *testing.T) {
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(before)
	for _, password := range []string{fakePassword, "wrong-" + fakePassword, fakePassword + "\n"} {
		dir := t.TempDir()
		put(t, dir, map[string]string{"postgresql.shop.db.username": "reader-name", "postgresql.shop.db.password": password, "redis.shop.cache.password": password})
		w := NewWatcher(fakeNumbers{err: context.DeadlineExceeded}, fakeRedis{}, fakeDatabases{}, AccountsAt{Dir: dir}, true)
		snapshot, err := json.Marshal(w.Look(context.Background(), []cluster.Pod{
			pod("db-0", "db", "postgres:17.2", "10.0.0.1", "", 5432, nil), pod("cache-0", "cache", "redis:8", "10.0.0.2", "", 6379, nil),
		}))
		if err != nil {
			t.Fatal(err)
		}
		if said := string(snapshot) + logged.String(); strings.Contains(said, fakePassword) || strings.Contains(said, "reader-name") {
			t.Errorf("账号出现在快照或日志里：%s", said)
		}
	}
}
