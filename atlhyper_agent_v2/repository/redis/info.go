// Package redis 向 Redis 要一遍 INFO。只读。用户给了账号就带着，没有给的只说要密码，⛔ 不猜、不去找别人的；⛔ 回答里不带密码。
package redis

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/middleware"
)

const (
	askTimeout = 3 * time.Second
	// maxReply 正常几 KB；答的多半不是 Redis 时不往下读
	maxReply = 1 << 20
	// askInfo 默认的几段就够，哨兵的也在里面
	askInfo = "*1\r\n$4\r\nINFO\r\n"
)

type infoRepository struct{}

// NewInfoRepository 创建问 Redis 的仓库
func NewInfoRepository() repository.RedisInfoRepository { return infoRepository{} }

// AskRedis 见 repository.RedisInfoRepository
func (infoRepository) AskRedis(ctx context.Context, address string, account *middleware.Account) middleware.RedisAnswer {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return middleware.RedisAnswer{State: middleware.StateUnreachable}
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return middleware.RedisAnswer{State: middleware.StateUnreachable}
	}
	question := askInfo
	if account != nil {
		if account.TLS { // 按 Pod 的地址连，证书上写的是名字，对不上：只加密，不核对是谁
			conn = tls.Client(conn, &tls.Config{InsecureSkipVerify: true})
		}
		question = askAuth(account) + askInfo
	}
	if _, err := io.WriteString(conn, question); err != nil {
		return middleware.RedisAnswer{State: middleware.StateUnreachable}
	}
	replies := bufio.NewReader(io.LimitReader(conn, maxReply))
	if account != nil {
		if line, err := replies.ReadString('\n'); err != nil {
			return middleware.RedisAnswer{State: middleware.StateUnreachable}
		} else if !strings.HasPrefix(line, "+") { // 密码不对；它没有设密码时给了密码也这样答
			return middleware.RedisAnswer{State: middleware.StateAccountRejected}
		}
	}
	text, state := readReply(replies)
	if state != middleware.StateOK {
		return middleware.RedisAnswer{State: state}
	}
	return parseInfo(text)
}

// askAuth 没有写用户名的是默认的那个用户
func askAuth(a *middleware.Account) string {
	words := []string{"AUTH", a.Username, string(a.Password)}
	if a.Username == "" {
		words = []string{"AUTH", string(a.Password)}
	}
	var out strings.Builder
	out.WriteString("*" + strconv.Itoa(len(words)) + "\r\n")
	for _, word := range words {
		out.WriteString("$" + strconv.Itoa(len(word)) + "\r\n" + word + "\r\n")
	}
	return out.String()
}

// readReply 一个应答。拒绝时第一个词是协议里定好的代号（NOAUTH、NOPERM、DENIED）
func readReply(r *bufio.Reader) (text, state string) {
	line, err := r.ReadString('\n')
	if timeout := net.Error(nil); errors.As(err, &timeout) && timeout.Timeout() {
		return "", middleware.StateUnreachable // 连上了却一直不答
	}
	line = strings.TrimRight(line, "\r\n")
	if code, isError := strings.CutPrefix(line, "-"); isError {
		if code, _, _ = strings.Cut(code, " "); code == "NOAUTH" {
			return "", middleware.StateNeedsPassword
		}
		return "", middleware.StateRefused
	}
	size, isBulk := strings.CutPrefix(line, "$")
	n, err := strconv.Atoi(size)
	if !isBulk || err != nil || n < 0 || n > maxReply {
		return "", middleware.StateRefused // 答的不是 Redis 的话：那个端口要 TLS，或根本不是它
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return "", middleware.StateUnreachable
	}
	return string(body), middleware.StateOK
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
