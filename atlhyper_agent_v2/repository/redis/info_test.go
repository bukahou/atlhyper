package redis

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/model_v3/middleware"
)

// answering 连上来的每一句都原样答 reply，答完就断；老的不会打招呼的那一种，招呼先答不认识
func answering(t *testing.T, reply string) string { return serving(t, reply, nil) }

// serving words 收到的每一句
func serving(t *testing.T, reply string, heard chan<- []string) string {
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
			r := bufio.NewReader(conn)
			for words := readWords(r); words != nil; words = readWords(r) {
				if heard != nil {
					heard <- words
				}
				if strings.EqualFold(words[0], "hello") && !strings.HasPrefix(reply, "-") && !strings.HasPrefix(reply, "HTTP") {
					_, _ = io.WriteString(conn, "-ERR unknown command 'HELLO'\r\n")
					continue
				}
				if strings.EqualFold(words[0], "auth") {
					_, _ = io.WriteString(conn, "+OK\r\n")
					continue
				}
				_, _ = io.WriteString(conn, reply)
				break
			}
			_ = conn.Close()
		}
	}()
	return l.Addr().String()
}

// readWords 一句话分成几个词，每个词前面写着多长
func readWords(r *bufio.Reader) (words []string) {
	number := func() int {
		line, err := r.ReadString('\n')
		if err != nil || len(line) < 4 {
			return 0
		}
		n, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
		return n
	}
	for range number() {
		word := make([]byte, number()+2)
		if _, err := io.ReadFull(r, word); err != nil {
			return nil
		}
		words = append(words, string(word[:len(word)-2]))
	}
	return words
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
func TestAskRedis_LogsInFirst(t *testing.T) {
	for username, want := range map[string]string{"": "default", "reader": "reader"} {
		heard := make(chan []string, 8)
		account := &middleware.Account{Username: username, Password: "a b\r\nc"}
		if got := NewInfoRepository().AskRedis(t.Context(), serving(t, bulk("role:master\r\n"), heard), account); got.State != "ok" || !got.Primary {
			t.Fatalf("密码对：%+v", got)
		}
		if hello := <-heard; !slices.Equal(hello, []string{"hello", "2", "auth", want, "a b\r\nc"}) {
			t.Errorf("打招呼时说的：%q", hello)
		}
		login := []string{"auth", "a b\r\nc"}
		if username != "" {
			login = []string{"auth", username, "a b\r\nc"}
		}
		if got := <-heard; !slices.Equal(got, login) {
			t.Errorf("不会打招呼的老版本，登录时说的：%q", got)
		}
		if got := <-heard; !slices.Equal(got, []string{"info"}) || len(heard) != 0 {
			t.Errorf("登录之后应当只问一句 INFO：%q，后面还有 %d 句", got, len(heard))
		}
	}
	if got := NewInfoRepository().AskRedis(t.Context(), answering(t, "-WRONGPASS invalid\r\n"), &middleware.Account{Password: "x"}); got.State != "account_rejected" {
		t.Errorf("密码不对：%s", got.State)
	}
}
