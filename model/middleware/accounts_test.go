package middleware

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/expr-lang/expr"
)

const fakePassword = "not-a-real-password"

func TestParseAccounts(t *testing.T) {
	accounts, unrecognized := ParseAccounts(map[string]string{
		"postgresql.shop.orders-db.username": "atlhyper", "postgresql.shop.orders-db.password": fakePassword,
		"postgresql.shop.v1.orders.username": "atlhyper", "postgresql.shop.v1.orders.password": fakePassword, "postgresql.shop.v1.orders.tls": "true\n",
		"redis.shop.cache.password":     fakePassword,
		"mysql.shop.only-user.username": "atlhyper", "mysql.shop.only-password.password": fakePassword,
		"mysql.shop.copied.username": "atlhyper", "mysql.shop.copied.password": PlaceholderPassword,
		"mysql.shop.from-file.username": "atlhyper", "mysql.shop.from-file.password": fakePassword + "\n",
		"mysql.shop.odd.username": "atlhyper", "mysql.shop.odd.password": fakePassword, "mysql.shop.odd.tls": "yes",
		"postgres.shop.a.password": "x", "redis.shop.password": "x", "redis..cache.password": "x", "redis.shop.cache.passwd": "x", "note": "x",
	})
	got := map[string]string{}
	for _, a := range accounts {
		got[a.Key()] = a.Namespace + "/" + a.Name + "/" + a.Problem
	}
	want := map[string]string{
		"postgresql.shop.orders-db": "shop/orders-db/", "postgresql.shop.v1.orders": "shop/v1.orders/", "redis.shop.cache": "shop/cache/",
		"mysql.shop.only-user": "shop/only-user/no_password", "mysql.shop.only-password": "shop/only-password/no_username",
		"mysql.shop.copied": "shop/copied/placeholder", "mysql.shop.from-file": "shop/from-file/whitespace", "mysql.shop.odd": "shop/odd/bad_tls",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) || unrecognized != 5 {
		t.Errorf("认成 %v（另有 %d 项认不出），应当是 %v（5 项）", got, unrecognized, want)
	}
	for _, a := range accounts {
		if a.TLS != (a.Name == "v1.orders") {
			t.Errorf("%s 的 tls 是 %v", a.Key(), a.TLS)
		}
	}
}

// 不论怎么打印都不出原文：整份账号拿去打日志、写成 JSON、放进报错里都一样
func TestPassword_NeverPrinted(t *testing.T) {
	accounts, _ := ParseAccounts(map[string]string{"redis.shop.cache.password": fakePassword})
	a := accounts[0]
	var logged bytes.Buffer
	for _, h := range []slog.Handler{slog.NewJSONHandler(&logged, nil), slog.NewTextHandler(&logged, nil)} {
		slog.New(h).Info("x", "account", a, "password", a.Password, "pointer", &a)
	}
	asJSON, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	for _, said := range []string{logged.String(), string(asJSON), fmt.Sprintf("%v %+v %#v %s %q %x", a, a, a, a.Password, a.Password, a.Password), fmt.Errorf("x: %v", &a).Error()} {
		if strings.Contains(said, fakePassword) || strings.Contains(said, fmt.Sprintf("%x", fakePassword)) {
			t.Errorf("密码出现在：%s", said)
		}
	}
}

func TestAccountRule(t *testing.T) {
	a := Account{Kind: KindPostgreSQL, Namespace: "shop", Name: "db"}
	redis := Account{Kind: KindRedis, Namespace: "shop", Name: "db"}
	for _, tc := range []struct {
		pod    string
		ns     string
		labels map[string]string
		want   bool
	}{
		{"db-0", "shop", nil, true}, // StatefulSet
		{"db", "shop", nil, true},   // 单独的 Pod
		{"db-7d9f8b6c5-x2x4z", "shop", map[string]string{"pod-template-hash": "7d9f8b6c5"}, true}, // Deployment
		{"db-x2x4z", "shop", nil, true},                                      // DaemonSet
		{"main-1", "shop", map[string]string{"cnpg.io/cluster": "db"}, true}, // Operator 写的集群名
		{"db-0", "other", nil, false},
		{"db-replica-0", "shop", nil, false},
		{"db-replica-7d9f8b6c5-x2x4z", "shop", map[string]string{"pod-template-hash": "7d9f8b6c5"}, false},
		{"mydb-0", "shop", nil, false},
		{"main-1", "shop", map[string]string{"cnpg.io/cluster": "dbx"}, false},
	} {
		env := func(image string, port int, name string) map[string]any {
			return map[string]any{"type": "port", "port": uint16(port), "name": name, "container_image": image,
				"pod": map[string]any{"name": tc.pod, "namespace": tc.ns, "labels": tc.labels}}
		}
		if got := matches(t, a.AccountRule(RolePostgreSQL), env("postgres:17.2", 5432, "")); got != tc.want {
			t.Errorf("%s/%s %v：归这份账号管 = %v，应当是 %v", tc.ns, tc.pod, tc.labels, got, tc.want)
		}
		// 给了密码的 Redis 不再不带密码收一遍，别的照旧
		if got := matches(t, RuleWithout(RoleRedis, []Account{redis}), env("redis:8", 6379, "")); got == tc.want {
			t.Errorf("%s/%s：不带密码的那一份收不收 = %v", tc.ns, tc.pod, got)
		}
	}
}

func matches(t *testing.T, rule string, env map[string]any) bool {
	t.Helper()
	program, err := expr.Compile(rule, expr.DisableBuiltin("type"))
	if err != nil {
		t.Fatalf("%s：%v", rule, err)
	}
	got, err := expr.Run(program, env)
	if err != nil {
		t.Fatalf("%s：%v", rule, err)
	}
	return got.(bool)
}
