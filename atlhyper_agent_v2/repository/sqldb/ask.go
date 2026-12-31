// Package sqldb 用用户给的只读账号登录 PostgreSQL、MySQL，问几句官方接收器不给的：最多接几个连接、是主是从、复制断没断。
// 登不上时说得出是连不上、账号不对，还是不给看：接收器只在自己的日志里记一行，分不出来。
//
// 登录与问一句照两家公开的协议写，只有用得到的那几步，没有加驱动。⛔ 任何回答、报错里都不带账号与密码。
package sqldb

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/middleware"
)

const (
	askTimeout = 5 * time.Second
	// maxMessage 正常几百字节；答的多半不是数据库时不往下读
	maxMessage = 1 << 20
)

type statusRepository struct{}

// NewStatusRepository 创建问数据库的仓库
func NewStatusRepository() repository.DatabaseStatusRepository { return statusRepository{} }

// refusal 对方明着不答应；state 是 middleware.State* 里的哪一种，code 是它自己给的代号
type refusal struct{ state, code string }

func (r refusal) Error() string { return "数据库不答应：" + r.code }

var errNotThisProtocol = refusal{middleware.StateRefused, "答的不是这种数据库的话"}

// AskDatabase 见 repository.DatabaseStatusRepository
func (statusRepository) AskDatabase(ctx context.Context, address string, account middleware.Account) middleware.DatabaseAnswer {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return middleware.DatabaseAnswer{State: middleware.StateUnreachable}
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return middleware.DatabaseAnswer{State: middleware.StateUnreachable}
	}
	ask := askPostgres
	if account.Kind == middleware.KindMySQL {
		ask = askMySQL
	}
	answer, err := ask(conn, account)
	if err != nil {
		if r := (refusal{}); errors.As(err, &r) {
			return middleware.DatabaseAnswer{State: r.state}
		}
		return middleware.DatabaseAnswer{State: middleware.StateUnreachable}
	}
	answer.State = middleware.StateOK
	return answer
}

// encrypted 按 Pod 的地址连，证书上写的是名字，对不上：只加密，不核对是谁
func encrypted(conn net.Conn) net.Conn {
	return tls.Client(conn, &tls.Config{InsecureSkipVerify: true})
}
