package redis

import (
	"context"
	"fmt"
	"io"
	"net"
	"reflect"
	"testing"

	"AtlHyper/model_v3/middleware"
)

// answering 每次连上来都原样答 reply 的服务
func answering(t *testing.T, reply string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = io.ReadFull(conn, make([]byte, len(askInfo)))
			_, _ = io.WriteString(conn, reply)
			_ = conn.Close()
		}
	}()
	return l.Addr().String()
}

func bulk(text string) string { return fmt.Sprintf("$%d\r\n%s\r\n", len(text), text) }

func TestAskRedis(t *testing.T) {
	closed := answering(t, "")
	gone, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = gone.Close()
	silent := int64(1)
	for name, tc := range map[string]struct {
		address string
		want    middleware.RedisAnswer
	}{
		"主": {answering(t, bulk("# Server\r\nredis_version:8.0.1\r\n# Clients\r\nmaxclients:10000\r\n# Memory\r\nmaxmemory_policy:allkeys-lru\r\n# Replication\r\nrole:master\r\nconnected_slaves:1\r\n"+
			"slave0:ip=10.0.0.8,port=6379,state=online,offset=90,lag=0\r\nmaster_repl_offset:100\r\n")),
			middleware.RedisAnswer{State: "ok", Version: "8.0.1", EvictionPolicy: "allkeys-lru", MaxClients: 10000, Primary: true, Offset: 100, Replicas: map[string]int64{"10.0.0.8:6379": 90}}},
		"从": {answering(t, bulk("role:slave\r\nmaster_host:10.0.0.7\r\nmaster_port:6379\r\nmaster_link_status:up\r\nmaster_last_io_seconds_ago:1\r\n")),
			middleware.RedisAnswer{State: "ok", Follows: []string{"10.0.0.7:6379"}, LinkUp: true, SilentSeconds: &silent}},
		"从，断着": {answering(t, bulk("role:slave\r\nmaster_host:10.0.0.7\r\nmaster_port:6379\r\nmaster_link_status:down\r\nmaster_last_io_seconds_ago:-1\r\n")),
			middleware.RedisAnswer{State: "ok", Follows: []string{"10.0.0.7:6379"}}},
		"哨兵": {answering(t, bulk("redis_mode:sentinel\r\nmaster0:name=cache,status=ok,address=10.0.0.7:6379,slaves=2,sentinels=3\r\n")),
			middleware.RedisAnswer{State: "ok", Follows: []string{"10.0.0.7:6379"}}},
		"要密码":        {answering(t, "-NOAUTH Authentication required.\r\n"), middleware.RedisAnswer{State: "needs_password"}},
		"受保护模式":      {answering(t, "-DENIED Redis is running in protected mode\r\n"), middleware.RedisAnswer{State: "refused"}},
		"没有权限":       {answering(t, "-NOPERM User default has no permissions\r\n"), middleware.RedisAnswer{State: "refused"}},
		"不是 Redis":   {answering(t, "HTTP/1.1 400 Bad Request\r\n"), middleware.RedisAnswer{State: "refused"}},
		"什么都不答就断了":   {closed, middleware.RedisAnswer{State: "refused"}},
		"没有在听":       {gone.Addr().String(), middleware.RedisAnswer{State: "unreachable"}},
		"说有很长，读到一半断": {answering(t, "$500\r\nrole:master\r\n"), middleware.RedisAnswer{State: "unreachable"}},
	} {
		if got := NewInfoRepository().AskRedis(context.Background(), tc.address, nil); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s：得到 %+v，要 %+v", name, got, tc.want)
		}
	}
}

// 给了账号的先登录再问；没有写用户名的是默认的那个用户，密码里有空格、换行也不会断成两条
func TestAskAuth(t *testing.T) {
	if got := askAuth(&middleware.Account{Password: "a b\r\nc"}); got != "*2\r\n$4\r\nAUTH\r\n$6\r\na b\r\nc\r\n" {
		t.Errorf("只有密码：%q", got)
	}
	if got := askAuth(&middleware.Account{Username: "reader", Password: "x"}); got != "*3\r\n$4\r\nAUTH\r\n$6\r\nreader\r\n$1\r\nx\r\n" {
		t.Errorf("有用户名：%q", got)
	}
	account := &middleware.Account{Password: "x"}
	if got := NewInfoRepository().AskRedis(context.Background(), answering(t, "-WRONGPASS invalid\r\n"), account); got.State != "account_rejected" {
		t.Errorf("密码不对：%s", got.State)
	}
	if got := NewInfoRepository().AskRedis(context.Background(), answering(t, "+OK\r\n$11\r\nrole:master\r\n"), account); got.State != "ok" || !got.Primary {
		t.Errorf("密码对：%+v", got)
	}
}
