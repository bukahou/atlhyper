//go:build realcluster

package realcluster

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/middleware"
)

const (
	redisOfTest = "deployment/single"
	// heldConnections 另外一直开着几个连接
	heldConnections = 5
	// redisAddress api 写的地址（manifests/shop.yaml 的 REDIS）
	redisAddress = "single.data:6379"
)

// redisSystems 主控说的各套，按编号；原文里不能有密码
func redisSystems(c *client) (map[string]model.MiddlewareSystem, error) {
	var raw json.RawMessage
	if err := c.get("/api/v2/observe/middleware", &raw); err != nil {
		return nil, err
	}
	if strings.Contains(string(raw), "placeholder-password") {
		return nil, fmt.Errorf("接口里有密码")
	}
	var list model.MiddlewareList
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	out := map[string]model.MiddlewareSystem{}
	for _, s := range list.Systems {
		out[s.ID] = s
	}
	if list.State != model.MiddlewareListed || len(out) != 3 {
		return out, fmt.Errorf("清单 %s，%d 套：%s", list.State, len(out), raw)
	}
	return out, nil
}

// infoOf 单个的那个 Redis 自己说的一项
func infoOf(t *testing.T, field string) float64 {
	t.Helper()
	for line := range strings.Lines(kubectl(t, "exec", "--namespace", "data", redisOfTest, "--", "redis-cli", "INFO")) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), field+":"); ok {
			n, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Fatalf("%s：%v", field, err)
			}
			return n
		}
	}
	t.Fatalf("INFO 里没有 %s", field)
	return 0
}

// useRedis 收到过一次数之后，放 10 MB、读中 90 次读空 10 次、另开几个连接一直占着。之后多久都行，十分钟内核对
func useRedis(t *testing.T, c *client) {
	eventually(t, 4*time.Minute, func() error {
		all, err := redisSystems(c)
		if err != nil {
			return err
		}
		if one := all["redis/data/single"]; one.Status.Code != "ok" || one.Instances[0].Redis == nil || one.Instances[0].Redis.EvictedPerMinute == nil {
			return fmt.Errorf("还没有两次的数：%+v", one)
		}
		return nil
	})
	kubectl(t, "exec", "--namespace", "data", redisOfTest, "--", "sh", "-c", `set -e
redis-cli EVAL "return redis.call('SET', 'big', string.rep('x', 10485760)).ok" 0
{ for i in $(seq 90); do echo STRLEN big; done; for i in $(seq 10); do echo "GET none$i"; done; } | redis-cli > /dev/null`)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	hold := exec.CommandContext(ctx, "kubectl", "exec", "--namespace", "data", redisOfTest, "--", "sh", "-c",
		fmt.Sprintf("for i in $(seq %d); do timeout 600 redis-cli SUBSCRIBE held > /dev/null & done; wait", heldConnections))
	if err := hold.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = hold.Wait() }() // 核对完就取消，退出码不看
	eventually(t, time.Minute, func() error {
		if n := infoOf(t, "connected_clients"); n < heldConnections {
			return fmt.Errorf("只连着 %v 个", n)
		}
		return nil
	})
}

// middlewareNumbers 认得出三套；数与 Redis 自己说的一样；要密码的说要密码；一主一从合成一套
func middlewareNumbers(t *testing.T, c *client) {
	near := func(got *model.MiddlewareUsage, want, within float64) bool {
		return got != nil && math.Abs(got.Used-want) <= within
	}
	var all map[string]model.MiddlewareSystem
	eventually(t, 3*time.Minute, func() (err error) {
		if all, err = redisSystems(c); err != nil {
			return err
		}
		one := all["redis/data/single"].Instances[0]
		clients, memory := infoOf(t, "connected_clients")-1, infoOf(t, "used_memory") // 去掉问这一句的自己
		if one.Redis == nil || one.Redis.HitPct == nil || *one.Redis.HitPct != 90 {
			return fmt.Errorf("读中的不是九成：%+v", one.Redis)
		}
		if !near(one.Connections, clients, 1) || one.Connections.Used < heldConnections || !near(one.Memory, memory, memory/5) || one.Memory.Used < 10<<20 {
			return fmt.Errorf("连接 %+v、内存 %+v；它自己说 %v、%v", one.Connections, one.Memory, clients, memory)
		}
		return nil
	})
	single := all["redis/data/single"]
	one := single.Instances[0]
	if single.Status.Tone != model.ToneOK || single.Version != "8.0.5" || len(single.Primaries) != 1 || one.StartedAt == nil || single.LastSeenAt == nil {
		t.Errorf("单个的：%+v", single)
	}
	if limit := one.Memory.Limit; limit == nil || *limit != 64<<20 || one.Memory.Pct == nil || !one.Redis.Evicts || one.Redis.EvictionPolicy != "allkeys-lru" {
		t.Errorf("内存的上限与满了怎么办：%+v %+v", one.Memory, one.Redis)
	}
	if limit := one.Connections.Limit; limit == nil || *limit != infoOf(t, "maxclients") {
		t.Errorf("最多接几个连接：%+v", one.Connections)
	}
	if one.Redis.CommandsPerSecond == nil || *one.Redis.CommandsPerSecond <= 0 || one.Redis.RejectedConnections == nil || *one.Redis.RejectedConnections != 0 {
		t.Errorf("命令与没有接的连接：%+v", one.Redis)
	}

	locked := all["redis/data/locked"]
	if locked.Status != (model.ViewStatus{Tone: model.ToneUnknown, Code: "needs_password"}) || len(locked.Instances) != 1 || locked.Instances[0].Memory != nil || locked.Instances[0].Redis != nil || locked.LastSeenAt != nil {
		t.Errorf("要密码的：%+v", locked)
	}

	eventually(t, 2*time.Minute, func() error {
		all, err := redisSystems(c)
		if err != nil {
			return err
		}
		pair := all["redis/data/pair"]
		if pair.Status.Tone != model.ToneOK || !slices.Equal(pair.Primaries, []string{"pair-0"}) || !slices.Equal(pair.Roles, []model.MiddlewareRole{{Role: "redis", Total: 2, OK: 2}}) {
			return fmt.Errorf("一主一从的：%+v", pair)
		}
		primary, replica := pair.Instances[0], pair.Instances[1]
		if primary.Pod != "pair-0" || primary.Replication != nil || replica.Replication == nil || !replica.Replication.LinkUp || replica.Replication.LagBytes == nil || *replica.Replication.LagBytes > 1<<20 {
			return fmt.Errorf("主 %+v，从 %+v", primary, replica.Replication)
		}
		return nil
	})
}

// middlewareUsers 单个的那个只有 api 在用：每个没有失败的请求问它一次，写的是 Service 的名字；另外两套没有人用
func middlewareUsers(t *testing.T, c *client) {
	want := float64(sent["api"].count + sent["web"].count - sent["web"].slow - sent["web"].fail)
	eventually(t, 3*time.Minute, func() error {
		all, err := redisSystems(c)
		if err != nil {
			return err
		}
		single := all["redis/data/single"]
		if !single.UsersKnown || len(single.Users) != 1 {
			return fmt.Errorf("在用的：%v %+v", single.UsersKnown, single.Users)
		}
		user := single.Users[0]
		if user.Namespace != "shop" || user.Service != "api" || user.ErrorPct != 0 || user.P95Ms <= 0 || !slices.Equal(user.Databases, []string{"0"}) || !slices.Equal(user.Addresses, []string{redisAddress}) {
			return fmt.Errorf("在用的：%+v", user)
		}
		if got := user.PerSecond * middleware.CallWindow.Seconds(); math.Abs(got-want) > want*0.05+10 {
			return fmt.Errorf("约 %.0f 次，该有 %.0f 次", got, want)
		}
		for _, id := range []string{"redis/data/locked", "redis/data/pair"} {
			if one := all[id]; !one.UsersKnown || len(one.Users) != 0 {
				return fmt.Errorf("%s 没有人用，写的是 %v %+v", id, one.UsersKnown, one.Users)
			}
		}
		return nil
	})
}
