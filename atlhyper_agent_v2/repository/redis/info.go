// Package redis 向 Redis 要一遍 INFO。只读。用户给了账号就带着，没有给的只说要密码，⛔ 不猜、不去找别人的；⛔ 回答、日志里不带密码。
package redis

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/logging"
	"github.com/redis/go-redis/v9/maintnotifications"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/middleware"
)

const askTimeout = 3 * time.Second

type infoRepository struct{}

// NewInfoRepository 创建问 Redis 的仓库
func NewInfoRepository() repository.RedisInfoRepository {
	logging.Disable() // 客户端自己的日志不要：没有问成是哪一种，由页面说
	return infoRepository{}
}

// AskRedis 见 repository.RedisInfoRepository
func (infoRepository) AskRedis(ctx context.Context, address string, account *middleware.Account) middleware.RedisAnswer {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	var reached, loggedIn atomic.Bool
	refusals := &firstRefusal{}
	options := &redis.Options{
		Addr: address, Protocol: 2, PoolSize: 1, ContextTimeoutEnabled: true,
		MaxRetries: -1, DialerRetries: 1, // 一分钟问一遍，不用再试
		DisableIdentity:          true, // 只读账号只许 INFO，别的一句都不多说
		MaintNotificationsConfig: &maintnotifications.Config{Mode: maintnotifications.ModeDisabled},
		OnConnect:                func(context.Context, *redis.Conn) error { loggedIn.Store(true); return nil },
	}
	if account != nil {
		options.Username, options.Password = account.Username, string(account.Password)
	}
	options.Dialer = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		reached.Store(true)
		if account != nil && account.TLS { // 按 Pod 的地址连，证书上写的是名字，对不上：只加密，不核对是谁
			return tls.Client(conn, &tls.Config{InsecureSkipVerify: true}), nil
		}
		return conn, nil
	}
	client := redis.NewClient(options)
	defer client.Close()
	client.AddHook(refusals)
	text, err := client.Info(ctx).Result()
	switch {
	case err == nil:
		return parseInfo(text)
	case !reached.Load():
		return middleware.RedisAnswer{State: middleware.StateUnreachable}
	}
	return middleware.RedisAnswer{State: why(err, refusals.said, account != nil && !loggedIn.Load())}
}

// why 没有问成是哪一种。拒绝时第一个词是协议里定好的代号（NOAUTH、NOPERM、DENIED）；said 是它最先明着不答应的那一句
func why(err, said error, loggingIn bool) string {
	refused := redis.Error(nil)
	if !errors.As(err, &refused) && said != nil { // 先说了不答应，接着就断了
		err = said
	}
	if errors.As(err, &refused) {
		code, _, _ := strings.Cut(refused.Error(), " ")
		switch {
		case loggingIn: // 密码不对；它没有设密码时给了密码也这样答
			return middleware.StateAccountRejected
		case code == "NOAUTH":
			return middleware.StateNeedsPassword
		}
		return middleware.StateRefused
	}
	timeout := net.Error(nil)
	if errors.As(err, &timeout) && timeout.Timeout() || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.Is(err, io.ErrUnexpectedEOF) || loggingIn {
		return middleware.StateUnreachable // 连上了却一直不答，答到一半断了
	}
	return middleware.StateRefused // 答的不是 Redis 的话：那个端口要 TLS，或根本不是它
}

// firstRefusal 客户端连上之后先打招呼，招呼被拒绝时不说、接着问；受保护的 Redis 只说一句就断，那一句要自己记下来
type firstRefusal struct{ said error }

func (f *firstRefusal) DialHook(next redis.DialHook) redis.DialHook { return next }

func (f *firstRefusal) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		err := next(ctx, cmd)
		if refused := redis.Error(nil); f.said == nil && errors.As(err, &refused) && !strings.HasPrefix(refused.Error(), "ERR ") { // ERR 是不会打招呼的老版本，不算
			f.said = err
		}
		return err
	}
}

func (f *firstRefusal) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

func parseInfo(text string) middleware.RedisAnswer {
	fields := map[string]string{}
	for line := range strings.Lines(text) {
		if key, value, ok := strings.Cut(strings.TrimRight(line, "\r\n"), ":"); ok {
			fields[key] = value
		}
	}
	out := middleware.RedisAnswer{
		State: middleware.StateOK, Version: fields["redis_version"], EvictionPolicy: fields["maxmemory_policy"],
		Primary: fields["role"] == "master", LinkUp: fields["master_link_status"] == "up",
	}
	if version := fields["valkey_version"]; version != "" { // Valkey 的 redis_version 一直停在 7.2.4，自己的另写
		out.Version = version
	}
	if host := fields["master_host"]; host != "" {
		out.Follows = append(out.Follows, net.JoinHostPort(host, fields["master_port"]))
	}
	if silent, err := strconv.ParseInt(fields["master_last_io_seconds_ago"], 10, 64); err == nil && silent >= 0 { // 断着时是 -1
		out.SilentSeconds = &silent
	}
	if most, err := strconv.ParseInt(fields["maxclients"], 10, 64); err == nil {
		out.MaxClients = most
	}
	offset, err := strconv.ParseInt(fields["master_repl_offset"], 10, 64)
	if err == nil {
		out.Offset = offset
	}
	for key, value := range fields {
		one := pairs(value)
		switch {
		case isNumbered(key, "master") && one["address"] != "": // 哨兵：master0:name=…,status=ok,address=10.0.0.7:6379,…
			out.Follows = append(out.Follows, one["address"])
		case isNumbered(key, "slave") && one["ip"] != "": // 主：slave0:ip=10.0.0.8,port=6379,state=online,offset=…,lag=0
			if at, err := strconv.ParseInt(one["offset"], 10, 64); err == nil {
				if out.Replicas == nil {
					out.Replicas = map[string]int64{}
				}
				out.Replicas[net.JoinHostPort(one["ip"], one["port"])] = at
			}
		}
	}
	return out
}

func isNumbered(key, prefix string) bool {
	number, ok := strings.CutPrefix(key, prefix)
	_, err := strconv.Atoi(number)
	return ok && err == nil
}

func pairs(value string) map[string]string {
	out := map[string]string{}
	for one := range strings.SplitSeq(value, ",") {
		if key, v, ok := strings.Cut(one, "="); ok {
			out[key] = v
		}
	}
	return out
}
