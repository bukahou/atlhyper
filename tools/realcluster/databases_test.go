//go:build realcluster

package realcluster

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/middleware"
)

const (
	postgresID = "postgresql/data/orders-db"
	mysqlID    = "mysql/data/stock-db"
	mariaID    = "mysql/data/notes-db"
	lockedID   = "redis/data/locked"

	adminPassword = "placeholder-password" // manifests 里写的那一个

	// mysqlClient 这一版官方镜像里，服务端的 socket 不在客户端默认去找的地方，所以走网络
	mysqlClient = "mysql --host=127.0.0.1 -uroot"
)

// accounts 给每一套建的只读账号用什么密码：像数字的、里面有各种会被展开的字符的
var accounts = map[string]string{
	postgresID: "000123",
	mysqlID:    "a$b\\c`d`${HOME}$$e",
	mariaID:    "tr$ue\\",
	lockedID:   "`1`$2\\\\3",
}

// databases 真的数据库：照页面给的那几步建账号、放进 Secret、重启，数就来了；放错的、放了又删掉的都不碍着别的数据
type databases struct {
	*client
	put        map[string]string // 各套放进 Secret 的命令，密码是对的
	oldStation bool
}

// TestDatabases 要的数据库只在一种入口的集群里装：与入口无关，一份就够
func TestDatabases(t *testing.T) {
	entry, oldStation := entryKind()
	if entry != "traefik" {
		t.Skip("只在 traefik 的集群里跑")
	}
	d := &databases{client: connect(t, "real-"+entry), oldStation: oldStation}
	d.start(t)
	for _, step := range []struct {
		name string
		run  func(t *testing.T)
	}{
		{"没有放账号的说要账号", d.withoutAccounts},
		{"照页面给的语句建账号", d.createAccounts},
		{"只放了错的：照样起得来，别的数据不断，错在哪说得出", d.onlyWrongOnes},
		{"改对了：不用重启就有数，应用的口一直开着；以前的清单说要重启一次", d.corrected},
		{"数与直接问数据库的对得上", d.numbers},
		{"同一个 Pod 只收了一遍，一套一分钟几行", d.rows},
		{"密码不在日志、配置与接口里", d.passwordsHidden},
		{"主从断了说断了，接上就好了", d.replicationBreaks},
		{"拿掉一套：不用重启就不收了，别的几套照收", d.oneRemoved},
		{"删掉 Secret 之后采集器单独重启一次，照样起得来", d.secretDeleted},
	} {
		t.Run(step.name, step.run)
	}
	if t.Failed() {
		t.Logf("采集器说的：\n%s", d.collectorComplaints(t))
	}
}

func (d *databases) start(t *testing.T) {
	kubectl(t, "apply", "--filename", "manifests/databases.yaml")
	for _, workload := range []string{"statefulset/orders-db", "statefulset/stock-db", "deployment/notes-db"} {
		kubectl(t, "rollout", "status", "--namespace", "data", workload, "--timeout=5m")
	}
	// 两个 MySQL 起来时各建了一遍自己的库，从头跟会撞上：先当成都还没有写过
	for _, pod := range []string{"stock-db-0", "stock-db-1"} {
		askMySQL(t, pod, "RESET BINARY LOGS AND GTIDS")
	}
	askMySQL(t, "stock-db-1", "CHANGE REPLICATION SOURCE TO SOURCE_HOST='stock-db-0.stock-db', SOURCE_USER='root', SOURCE_PASSWORD='"+adminPassword+"', SOURCE_AUTO_POSITION=1, GET_SOURCE_PUBLIC_KEY=1; START REPLICA; SET GLOBAL read_only=1")
	askPostgres(t, "orders-db-0", "CREATE TABLE parts AS SELECT n, repeat('x', 1000) AS note FROM generate_series(1, 20000) n")
	askMySQL(t, "stock-db-0", "CREATE DATABASE stock; CREATE TABLE stock.parts (n INT PRIMARY KEY, note VARCHAR(100))")
	for _, one := range []struct{ pod, command string }{
		{"orders-db-0", "for i in $(seq 5); do psql -U postgres -qc 'SELECT pg_sleep(1800)' & done; wait"},
		{"stock-db-0", "export MYSQL_PWD=" + adminPassword + "; for i in $(seq 5); do " + mysqlClient + " -e 'SELECT SLEEP(1800)' & done; wait"},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		hold := exec.CommandContext(ctx, "kubectl", "exec", "--namespace", "data", one.pod, "--", "sh", "-c", one.command)
		if err := hold.Start(); err != nil {
			t.Fatal(err)
		}
		go func() { _ = hold.Wait() }() // 跑完就取消，退出码不看
	}
}

func inData(t *testing.T, workload string, command ...string) string {
	t.Helper()
	return kubectl(t, append([]string{"exec", "--namespace", "data", workload, "--"}, command...)...)
}

func askPostgres(t *testing.T, pod, sql string) string {
	t.Helper()
	return inData(t, pod, "psql", "--username=postgres", "--set=ON_ERROR_STOP=1", "-Atqc", sql)
}

func askMySQL(t *testing.T, workload, sql string) string {
	t.Helper()
	program := mysqlClient
	if strings.Contains(workload, "notes-db") {
		program = "mariadb -uroot"
	}
	return inData(t, workload, "sh", "-c", "MYSQL_PWD="+adminPassword+" exec "+program+` -N -B -e "$0"`, sql)
}

func number(t *testing.T, text string) float64 {
	t.Helper()
	n, err := strconv.ParseFloat(text, 64)
	if err != nil {
		t.Fatalf("不是数：%q", text)
	}
	return n
}

// list 主控说的；原文里不能有密码
func (d *databases) list() (list model.MiddlewareList, err error) {
	var raw json.RawMessage
	if err := d.get("/api/v2/observe/middleware", &raw); err != nil {
		return list, err
	}
	if whose := leaked(string(raw)); whose != "" {
		return list, fmt.Errorf("接口里有 %s 的密码", whose)
	}
	return list, json.Unmarshal(raw, &list)
}

// all 各套，按编号
func (d *databases) all() (map[string]model.MiddlewareSystem, error) {
	list, err := d.list()
	out := map[string]model.MiddlewareSystem{}
	for _, s := range list.Systems {
		out[s.ID] = s
	}
	return out, err
}

// states 等到各套都是说好的那一种
func (d *databases) states(t *testing.T, limit time.Duration, want map[string]string) {
	t.Helper()
	eventually(t, limit, func() error {
		all, err := d.all()
		if err != nil {
			return err
		}
		for id, code := range want {
			if got := all[id].Status.Code; got != code {
				return fmt.Errorf("%s 是 %q，该是 %q：%s", id, got, code, asJSON(all[id].Instances))
			}
		}
		return nil
	})
}

func (d *databases) withoutAccounts(t *testing.T) {
	d.states(t, 3*time.Minute, map[string]string{postgresID: "needs_account", mysqlID: "needs_account", mariaID: "needs_account", lockedID: "needs_password"})
}

// quoted 密码写进 SQL 的引号里：PostgreSQL 只有引号要写两遍，MySQL 的反斜杠也要
func quoted(id, password string) string {
	if id == lockedID {
		return password // redis-cli 单引号里的反斜杠原样
	}
	if strings.HasPrefix(id, "mysql/") {
		return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(password)
	}
	return strings.ReplaceAll(password, `'`, `''`)
}

// step 页面上给的一步，占位的密码换成 password
func (d *databases) step(t *testing.T, id string, code model.MiddlewareAccessStepCode, password string) string {
	t.Helper()
	all, err := d.all()
	if err != nil {
		t.Fatal(err)
	}
	access := all[id].Access
	if access == nil || !access.Mounted {
		t.Fatalf("%s 没有写怎么给账号：%s", id, asJSON(access))
	}
	at := slices.IndexFunc(access.Steps, func(s model.MiddlewareAccessStep) bool { return s.Code == code })
	if at < 0 {
		t.Fatalf("%s 没有 %s 这一步：%s", id, code, asJSON(access))
	}
	return strings.ReplaceAll(access.Steps[at].Text, access.Placeholder, password)
}

func (d *databases) createAccounts(t *testing.T) {
	d.put = map[string]string{}
	for id, password := range accounts {
		d.put[id] = d.step(t, id, model.MiddlewareAccessPut, strings.ReplaceAll(password, "'", `'\''`))
		text := d.step(t, id, model.MiddlewareAccessCreate, quoted(id, password))
		switch id {
		case postgresID:
			askPostgres(t, "orders-db-0", text)
		case mysqlID:
			askMySQL(t, "stock-db-0", text)
		case mariaID:
			askMySQL(t, "deployment/notes-db", text)
		default: // 照原样写进 redis-cli 里，引号由它去掉
			if said := inData(t, "deployment/locked", "sh", "-c", "printf '%s\\n' \"$0\" | redis-cli --no-auth-warning -a "+adminPassword, text); said != "OK" {
				t.Fatalf("Redis 建账号：%s", said)
			}
		}
	}
}

func bash(t *testing.T, command string) {
	t.Helper()
	if out, err := exec.Command("bash", "-c", "set -o pipefail; "+command).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func keyOf(id string) string { return strings.ReplaceAll(id, "/", ".") }

func (d *databases) restart(t *testing.T) {
	t.Helper()
	kubectl(t, "rollout", "restart", "--namespace", "atlhyper", "statefulset/atlhyper-station")
	kubectl(t, "rollout", "status", "--namespace", "atlhyper", "statefulset/atlhyper-station", "--timeout=5m")
}

// othersArrive 从现在起，不要账号的 Redis 与节点的数照样进来
func (d *databases) othersArrive(t *testing.T) {
	t.Helper()
	since := time.Now().Unix()
	eventually(t, 3*time.Minute, func() error {
		for what, where := range map[string]string{
			"单个的 Redis": "ServiceName = '" + middleware.JobName + "' AND ResourceAttributes['k8s.pod.name'] LIKE 'single-%'",
			"节点":        "MetricName = 'node_load1'",
		} {
			if askStore(t, fmt.Sprintf("SELECT count() FROM otel_metrics_gauge WHERE %s AND TimeUnix > fromUnixTimestamp(%d)", where, since)) == 0 {
				return fmt.Errorf("%s的数没有再来", what)
			}
		}
		return nil
	})
}

func (d *databases) onlyWrongOnes(t *testing.T) {
	bash(t, d.step(t, mariaID, model.MiddlewareAccessPut, "not-this-one"))
	bash(t, d.step(t, postgresID, model.MiddlewareAccessPut, middleware.PlaceholderPassword))
	bash(t, `kubectl patch secret `+middleware.AccountsSecret+` -n atlhyper --type=merge -p '{"stringData":{"`+keyOf(mysqlID)+`.password":"whatever","postgresql.data.nowhere.username":"atlhyper","something-else":"whatever"}}'`)
	if d.oldStation {
		d.restart(t)
	}
	d.othersArrive(t)
	d.states(t, 3*time.Minute, map[string]string{postgresID: "account_invalid", mysqlID: "account_invalid", mariaID: "account_rejected", lockedID: "needs_password"})
	list, err := d.list()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(list.UnmatchedKeys, []string{"postgresql.data.nowhere"}) || list.UnrecognizedKeys != 1 {
		t.Errorf("对不上的 %v，认不出的 %d 项", list.UnmatchedKeys, list.UnrecognizedKeys)
	}
	for _, s := range list.Systems {
		want := map[string]string{postgresID: middleware.AccountPlaceholder, mysqlID: middleware.AccountNoUsername}[s.ID]
		if want != "" && (s.Access == nil || s.Access.Keys[0].Problem != want) {
			t.Errorf("%s 错在哪：%s，该是 %s", s.ID, asJSON(s.Access), want)
		}
	}
}

// takesEffect 换了账号之后多久之内要用上：K8s 把新的内容放进 Pod 最多一分半，其余是我们自己的
const takesEffect = 150 * time.Second

// withoutRestart change 换账号，直到 want 都到了：Pod 还是那一个、采集器的容器没有重启、应用往里送的口一次都没有关过
func (d *databases) withoutRestart(t *testing.T, change func(), want map[string]string) {
	t.Helper()
	pod := stationPod(t)
	same := func() string {
		return kubectl(t, "get", "pod", "--namespace", "atlhyper", pod, "--output", `jsonpath={.metadata.uid} {.status.containerStatuses[?(@.name=="collector")].restartCount}`)
	}
	before, address := same(), kubectl(t, "get", "pod", "--namespace", "atlhyper", pod, "--output", "jsonpath={.status.podIP}")
	ctx, cancel := context.WithCancel(t.Context())
	refused := make(chan []string, 1)
	var sent int
	go func() {
		var problems []string
		for ctx.Err() == nil {
			response, err := http.Post("http://"+net.JoinHostPort(address, "4318")+"/v1/metrics", "application/json", strings.NewReader("{}"))
			if err == nil {
				_ = response.Body.Close()
				if response.StatusCode != http.StatusOK {
					err = errors.New(response.Status)
				}
			}
			if sent++; err != nil {
				problems = append(problems, time.Now().UTC().Format(time.TimeOnly)+" "+err.Error())
			}
			time.Sleep(100 * time.Millisecond)
		}
		refused <- problems
	}()
	began := time.Now()
	change()
	d.states(t, takesEffect, want)
	t.Logf("换了账号之后 %s 用上了", time.Since(began).Round(time.Second))
	cancel()
	if problems := <-refused; len(problems) > 0 || sent < 20 {
		t.Errorf("往采集器送了 %d 次，没有收下的 %d 次：%.500s", sent, len(problems), strings.Join(problems, "；"))
	}
	if after := same(); after != before {
		t.Errorf("Pod 与采集器重启的次数：先是 %s，后是 %s", before, after)
	}
}

// oneRemoved 说明书里只拿掉一套的那条命令
func (d *databases) oneRemoved(t *testing.T) {
	remove := func() {
		bash(t, `kubectl patch secret `+middleware.AccountsSecret+` -n atlhyper --type=json -p '[
  {"op": "remove", "path": "/data/`+keyOf(mariaID)+`.username"},
  {"op": "remove", "path": "/data/`+keyOf(mariaID)+`.password"}]'`)
		if left := kubectl(t, "get", "secret", "--namespace", "atlhyper", middleware.AccountsSecret, "--output", "go-template={{len .data}}"); left != "6" {
			t.Errorf("拿掉一套之后剩 %s 项", left)
		}
	}
	if d.oldStation {
		remove()
		return
	}
	d.withoutRestart(t, remove, map[string]string{postgresID: "ok", mysqlID: "ok", mariaID: "needs_account", lockedID: "ok"})
	d.othersArrive(t)
	time.Sleep(20 * time.Second) // 采集器停之前攒着的写完
	since := time.Now().Unix()
	count := func(pods string) int {
		return askStore(t, fmt.Sprintf("SELECT count() FROM otel_metrics_sum WHERE ServiceName = '%s' AND ResourceAttributes['k8s.pod.name'] LIKE '%s' AND TimeUnix > fromUnixTimestamp(%d)", middleware.JobName, pods, since))
	}
	eventually(t, 3*time.Minute, func() error {
		if count("orders-db-0") == 0 || count("stock-db-0") == 0 {
			return errors.New("没有拿掉的那几套，数没有再来")
		}
		return nil
	})
	if got := count("notes-db-%"); got != 0 {
		t.Errorf("拿掉的那一套还收了 %d 条", got)
	}
}

func (d *databases) corrected(t *testing.T) {
	if !d.oldStation {
		want := map[string]string{}
		d.withoutRestart(t, func() {
			kubectl(t, "delete", "secret", "--namespace", "atlhyper", middleware.AccountsSecret)
			for id, put := range d.put {
				bash(t, put)
				want[id] = "ok"
			}
		}, want)
		return
	}
	kubectl(t, "delete", "secret", "--namespace", "atlhyper", middleware.AccountsSecret)
	want := map[string]string{}
	for id, put := range d.put {
		bash(t, put)
		want[id] = "needs_restart"
	}
	d.states(t, 4*time.Minute, want)
	all, err := d.all()
	if err != nil {
		t.Fatal(err)
	}
	if steps := all[postgresID].Access.Steps; len(steps) != 1 || steps[0].Code != model.MiddlewareAccessRestart {
		t.Errorf("只差重启的：%+v", steps)
	}
}

func (d *databases) numbers(t *testing.T) {
	if d.oldStation {
		bash(t, d.step(t, postgresID, model.MiddlewareAccessRestart, ""))
		kubectl(t, "rollout", "status", "--namespace", "atlhyper", "statefulset/atlhyper-station", "--timeout=5m")
	}
	d.states(t, 5*time.Minute, map[string]string{postgresID: "ok", mysqlID: "ok", mariaID: "ok", lockedID: "ok"})
	eventually(t, 3*time.Minute, func() error { // 每秒多少要两次的数才算得出来
		all, err := d.all()
		if err != nil {
			return err
		}
		for _, id := range []string{postgresID, mysqlID, mariaID} {
			if one := all[id].Instances[0].Database; one == nil || one.CommitsPerSecond == nil && one.QueriesPerSecond == nil {
				return fmt.Errorf("%s 还没有每秒多少：%s", id, asJSON(one))
			}
		}
		return nil
	})
	t.Logf("收来的：\n%s", askStoreText(t, `SELECT ResourceAttributes['k8s.pod.name'] AS pod, MetricName, toString(Attributes), toString(mapFilter((k, v) -> k NOT LIKE 'k8s%', ResourceAttributes)), argMax(Value, TimeUnix), count()
		FROM (SELECT ResourceAttributes, MetricName, Attributes, Value, TimeUnix, ServiceName FROM otel_metrics_gauge UNION ALL SELECT ResourceAttributes, MetricName, Attributes, Value, TimeUnix, ServiceName FROM otel_metrics_sum)
		WHERE ServiceName = '`+middleware.JobName+`' AND ResourceAttributes['k8s.namespace.name'] = 'data' AND TimeUnix > now() - INTERVAL 10 MINUTE
		GROUP BY ALL ORDER BY pod, MetricName, 3`))

	all, err := d.all()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{postgresID, mysqlID, mariaID, lockedID} {
		t.Logf("%s：%s", id, asJSON(all[id]))
	}
	near := func(what string, u *model.MiddlewareUsage, used, most float64) {
		t.Helper()
		if u == nil || math.Abs(u.Used-used) > 2 || u.Used < 5 || u.Limit == nil || *u.Limit != most {
			t.Errorf("%s 的连接 %s；它自己说 %v / %v", what, asJSON(u), used, most)
		}
	}
	follows := func(what string, one model.MiddlewareInstance) {
		t.Helper()
		if r := one.Replication; r == nil || !r.LinkUp || r.LagSeconds == nil || *r.LagSeconds > 5 {
			t.Errorf("%s 的复制：%s", what, asJSON(r))
		}
	}
	if pg := all[postgresID]; len(pg.Instances) != 2 || pg.Instances[0].Pod != "orders-db-0" || pg.Version != "17.12" {
		t.Errorf("PostgreSQL：%s", asJSON(pg))
	} else {
		near("PostgreSQL", pg.Instances[0].Connections, number(t, askPostgres(t, "orders-db-0", "SELECT count(*) - 1 FROM pg_stat_activity WHERE datname IS NOT NULL")), number(t, askPostgres(t, "orders-db-0", "SHOW max_connections")))
		follows("PostgreSQL", pg.Instances[1])
		one := pg.Instances[0].Database
		size := number(t, askPostgres(t, "orders-db-0", "SELECT sum(pg_database_size(oid)) FROM pg_database WHERE NOT datistemplate"))
		if one == nil || one.SizeBytes == nil || math.Abs(*one.SizeBytes-size) > size/20 || one.CommitsPerSecond == nil || *one.CommitsPerSecond <= 0 || one.HitPct == nil || one.Deadlocks == nil || !slices.Equal(pg.Primaries, []string{"orders-db-0"}) {
			t.Errorf("PostgreSQL 的读数 %s；它自己说有 %v 字节", asJSON(one), size)
		}
	}
	for id, workload := range map[string]string{mysqlID: "stock-db-0", mariaID: "deployment/notes-db"} {
		one := all[id].Instances[0].Database
		if pool := number(t, askMySQL(t, workload, "SELECT @@innodb_buffer_pool_size")); one == nil || one.Buffer == nil || one.Buffer.Limit == nil || *one.Buffer.Limit != pool || one.Buffer.Used <= 0 || one.Buffer.Used > pool || one.QueriesPerSecond == nil || *one.QueriesPerSecond <= 0 || one.SlowPerMinute == nil {
			t.Errorf("%s 的读数 %s；它自己说缓冲池 %v", id, asJSON(one), pool)
		}
	}
	if my := all[mysqlID]; len(my.Instances) != 2 || my.Instances[0].Pod != "stock-db-0" || my.Version != "8.4.13" {
		t.Errorf("MySQL：%s", asJSON(my))
	} else {
		near("MySQL", my.Instances[0].Connections, number(t, askMySQL(t, "stock-db-0", "SELECT VARIABLE_VALUE - 1 FROM performance_schema.global_status WHERE VARIABLE_NAME = 'Threads_connected'")), number(t, askMySQL(t, "stock-db-0", "SELECT @@max_connections")))
		follows("MySQL", my.Instances[1])
	}
}

// rows 每条序列一分钟只有一个点：给了密码的 Redis 不会又被不带密码的那一份收一遍
func (d *databases) rows(t *testing.T) {
	const points = `FROM (SELECT ResourceAttributes['k8s.pod.name'] AS pod, MetricName, Attributes, ResourceAttributes, TimeUnix FROM otel_metrics_gauge WHERE ServiceName = '` + middleware.JobName + `'
		UNION ALL SELECT ResourceAttributes['k8s.pod.name'], MetricName, Attributes, ResourceAttributes, TimeUnix FROM otel_metrics_sum WHERE ServiceName = '` + middleware.JobName + `')
		WHERE TimeUnix > now() - INTERVAL 3 MINUTE `
	// 正常 3 个；头尾各可能多 1 个，采集器重新读配置时再多 1 个；收了两遍至少 6 个
	if most := askStore(t, "SELECT max(n) FROM (SELECT count() AS n "+points+"GROUP BY pod, MetricName, toString(Attributes), toString(ResourceAttributes))"); most > 5 {
		t.Errorf("三分钟里一条序列有 %d 个点", most)
	}
	t.Logf("各个 Pod 几条序列（一分钟就是几行）：\n%s", askStoreText(t, "SELECT pod, uniqExact(MetricName, toString(Attributes), toString(ResourceAttributes)) "+points+"GROUP BY pod ORDER BY pod"))
}

// digits 像 000123 这样的在时刻、编号里会碰巧出现，前后不是数字的才算
var digits = regexp.MustCompile(`(^|[^0-9.])000123([^0-9]|$)`)

// encoded 抄给采集器的那一份里的写法
func encoded(password string) string { return base64.StdEncoding.EncodeToString([]byte(password)) }

// leaked 里面有哪一套的密码；没有为空
func leaked(text string) string {
	for id, password := range accounts {
		if password == "000123" && digits.MatchString(text) || password != "000123" && strings.Contains(text, password) || strings.Contains(text, encoded(password)) {
			return id
		}
	}
	if strings.Contains(text, adminPassword) || strings.Contains(text, "not-this-one") {
		return "管理员的、写错的那一个"
	}
	return ""
}

// volume Station 的 Pod 里一个卷现在的内容，从这台机器上直接读
func volume(t *testing.T, name string) string {
	t.Helper()
	uid := kubectl(t, "get", "pod", "--namespace", "atlhyper", stationPod(t), "--output", "jsonpath={.metadata.uid}")
	out, err := exec.Command("sudo", "sh", "-c", "cat /var/lib/kubelet/pods/"+uid+"/volumes/kubernetes.io~empty-dir/"+name+"/*").Output()
	if err != nil {
		t.Fatalf("读不了 %s：%v", name, err)
	}
	return string(out)
}

func (d *databases) passwordsHidden(t *testing.T) {
	logs := kubectl(t, "logs", "--namespace", "atlhyper", stationPod(t), "--all-containers", "--tail=-1") +
		kubectl(t, "logs", "--namespace", "atlhyper", "--selector", "app.kubernetes.io/component=controller", "--all-containers", "--tail=-1")
	config := kubectl(t, "get", "pod", "--namespace", "atlhyper", "--output", "yaml")
	if !strings.Contains(logs, "atlhyper") || !strings.Contains(config, middleware.AccountsSecret) {
		t.Error("日志或 Pod 没有读到") // 找得到该有的，才算真的找过
	}
	if d.oldStation {
		config = volume(t, "collector-config")
		if !strings.Contains(config, "postgresql/data.orders-db") {
			t.Error("采集器的配置没有读到")
		}
	}
	for what, text := range map[string]string{"日志": logs, "采集器的配置": config} {
		if id := leaked(text); id != "" {
			t.Errorf("%s里有 %s 的密码", what, id)
		}
	}
	if !d.oldStation {
		return
	}
	if copied := volume(t, "collector-accounts"); !strings.Contains(copied, encoded("000123")) {
		t.Error("抄给采集器的那一份里找不到密码：找的办法不对")
	}
}

func (d *databases) replicationBreaks(t *testing.T) {
	link := func(code string) {
		t.Helper()
		eventually(t, 4*time.Minute, func() error {
			all, err := d.all()
			if err != nil {
				return err
			}
			for _, id := range []string{postgresID, mysqlID} {
				if one := all[id]; len(one.Instances) != 2 || one.Instances[1].Status.Code != code {
					return fmt.Errorf("%s 的从该是 %s：%s", id, code, asJSON(one.Instances))
				}
			}
			return nil
		})
	}
	before := askPostgres(t, "orders-db-1", "SHOW primary_conninfo")
	follow := func(conninfo string) {
		askPostgres(t, "orders-db-1", "ALTER SYSTEM SET primary_conninfo = '"+strings.ReplaceAll(conninfo, "'", "''")+"'")
		askPostgres(t, "orders-db-1", "SELECT pg_reload_conf()")
	}
	follow("host=127.0.0.1 port=1 user=nobody")
	askMySQL(t, "stock-db-1", "STOP REPLICA")
	link("link_down")
	follow(before)
	askMySQL(t, "stock-db-1", "START REPLICA")
	link("ok")
}

func (d *databases) secretDeleted(t *testing.T) {
	kubectl(t, "delete", "secret", "--namespace", "atlhyper", middleware.AccountsSecret)
	pod := stationPod(t)
	restarts := func() string {
		return kubectl(t, "get", "pod", "--namespace", "atlhyper", pod, "--output", `jsonpath={.status.containerStatuses[?(@.name=="collector")].restartCount}{.status.containerStatuses[?(@.name=="collector")].ready}`)
	}
	eventually(t, 3*time.Minute, func() error { // 挂着的那几个文件跟着没了，才是要看的那种情形
		uid := kubectl(t, "get", "pod", "--namespace", "atlhyper", pod, "--output", "jsonpath={.metadata.uid}")
		if out, _ := exec.Command("sudo", "ls", "/var/lib/kubelet/pods/"+uid+"/volumes/kubernetes.io~secret/middleware-accounts").Output(); len(bytes.TrimSpace(out)) > 0 {
			return fmt.Errorf("Secret 里的文件还挂着：%s", out)
		}
		return nil
	})
	if out, err := exec.Command("bash", "-c", `sudo k3s crictl stop "$(sudo k3s crictl ps --quiet --name '^collector$' --label io.kubernetes.pod.name=`+pod+`)"`).CombinedOutput(); err != nil {
		t.Fatalf("停采集器：%v %s", err, out)
	}
	eventually(t, 2*time.Minute, func() error {
		if got := restarts(); got != "1true" {
			return fmt.Errorf("采集器重启的次数与好没好：%s", got)
		}
		return nil
	})
	d.othersArrive(t)
	since := time.Now().Unix()
	if !d.oldStation { // 每次起来都重新读，删掉的就不收了；以前的清单里读的是另抄的一份，照样收
		time.Sleep(2 * time.Minute)
		if got := askStore(t, fmt.Sprintf("SELECT count() FROM otel_metrics_sum WHERE ServiceName = '%s' AND ResourceAttributes['k8s.pod.name'] = 'orders-db-0' AND TimeUnix > fromUnixTimestamp(%d)", middleware.JobName, since)); got != 0 {
			t.Errorf("账号删掉之后还收了 %d 条", got)
		}
		d.states(t, 2*time.Minute, map[string]string{postgresID: "needs_account", mysqlID: "needs_account", mariaID: "needs_account", lockedID: "needs_password"})
		return
	}
	eventually(t, 3*time.Minute, func() error {
		got := strings.Fields(askStoreText(t, fmt.Sprintf("SELECT DISTINCT ResourceAttributes['k8s.pod.name'] AS pod FROM otel_metrics_sum WHERE ServiceName = '%s' AND ResourceAttributes['k8s.namespace.name'] = 'data' AND TimeUnix > fromUnixTimestamp(%d)", middleware.JobName, since)))
		for _, one := range []string{"orders-db-0", "stock-db-0"} {
			if !slices.Contains(got, one) {
				return fmt.Errorf("%s 的数没有再来，来了的 %v", one, got)
			}
		}
		return nil
	})
	d.states(t, 2*time.Minute, map[string]string{postgresID: "needs_account", mysqlID: "needs_account", mariaID: "needs_account", lockedID: "needs_password"})
}

// collectorComplaints 采集器的警告与报错，同一句只留最后一次
func (d *databases) collectorComplaints(t *testing.T) string {
	last := map[string]string{}
	var order []string
	for line := range strings.Lines(kubectl(t, "logs", "--namespace", "atlhyper", stationPod(t), "--container", "collector", "--tail=-1")) {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) < 3 || fields[1] == "info" {
			continue
		}
		short := fmt.Sprintf("%.200s", fields[2])
		if last[short] == "" {
			order = append(order, short)
		}
		last[short] = fmt.Sprintf("%.900s", strings.TrimSpace(line))
	}
	var out strings.Builder
	for _, short := range order {
		fmt.Fprintln(&out, last[short])
	}
	return out.String()
}
