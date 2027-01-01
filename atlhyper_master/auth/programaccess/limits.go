package programaccess

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/bukahou/akasha/pkg/idp/mcpaccess"
	"github.com/bukahou/akasha/pkg/idp/store"
	"github.com/bukahou/akasha/pkg/idp/store/sqlstore"
)

// 授权端点不登录就能来，每来一次在库里留一行，等人登录、点允许（10 分钟内有效）。来得多快由入口限（api/gateway/program_door.go）；
// 这里限一行多长、一共留几行，两样乘起来就是它最多占多少库：约 6 MiB。
const (
	// maxParameterBytes 一个参数的名字、值各最长多少字节。认识的程序里最长的是说明文件与回调的网址，不到 100；
	// state 是程序自己的随机串，几十到两三百
	maxParameterBytes = 512
	// maxAuthorizeBytes 全部参数写成查询串之后最长多少字节；平常的不到 600。内核自己的上限是 2048
	maxAuthorizeBytes = 1536
	// maxWaiting 等人点允许的请求一共最多留几个 = 入口合计每分钟最多放进来的 300 个 × 有效的 10 分钟：平时碰不到，
	// 入口的计数重新开始（主控重启）时靠它兜底
	maxWaiting = 3000
)

var (
	errTooManyWaiting = errors.New("等人点允许的连接请求太多了，过几分钟再试")
	errMalformedForm  = errors.New("表单读不完整")
)

// boundAuthorize 参数太长的不交给内核，到允许页上说明（这时回调地址还没核对过，不能送回给程序）
func boundAuthorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := checkAuthorizeSize(r); err != nil {
			log.InfoContext(r.Context(), "授权请求太长或读不完整，没有接", "err", err)
			requestFailed(w, r, &mcpaccess.RequestFailure{Reason: mcpaccess.ReasonInvalidRequest})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func checkAuthorizeSize(r *http.Request) error {
	parameters, size := url.Values(nil), len(r.URL.RawQuery)
	if r.Method == http.MethodPost {
		// ⚠️ 读不完整的不能放过去：请求记得表单已经读过，内核再读时不会报错，会把剩下的当成完整的
		if err := r.ParseForm(); err != nil {
			return errMalformedForm
		}
		parameters, size = r.Form, len(r.Form.Encode())
	} else {
		parameters, _ = url.ParseQuery(r.URL.RawQuery) // 写坏的留给内核回答
	}
	if size > maxAuthorizeBytes {
		return fmt.Errorf("全部参数 %d 字节，最多 %d", size, maxAuthorizeBytes)
	}
	for name, values := range parameters {
		for _, value := range values {
			if len(name) > maxParameterBytes || len(value) > maxParameterBytes {
				return fmt.Errorf("有一个参数的名字 %d 字节、值 %d 字节，各最多 %d", len(name), len(value), maxParameterBytes)
			}
		}
	}
	return nil
}

// boundedRecords 内核的存储，等人点允许的请求最多留 maxWaiting 个
type boundedRecords struct {
	*sqlstore.MCPRecords
	db *sql.DB
}

var _ store.MCPRecords = boundedRecords{}

// ParkRequest 过期的先清掉（内核一小时清一次，而且过期后再留一小时）；还是满的就不留新的，已经在等的不受影响。
// 数完与写进去之间没有锁：同时来的几个可能都写进去，多出来的不超过同时在处理的个数
func (b boundedRecords) ParkRequest(ctx context.Context, p *store.ParkedRequest) error {
	now := time.Now().Unix()
	var all, expired int
	if err := b.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(expires_at <= ?), 0) FROM idp_mcp_requests`, now).Scan(&all, &expired); err != nil {
		return fmt.Errorf("数等人点允许的请求: %w", err)
	}
	if expired > 0 {
		if _, err := b.db.ExecContext(ctx, `DELETE FROM idp_mcp_requests WHERE expires_at <= ?`, now); err != nil {
			return fmt.Errorf("清掉过期的连接请求: %w", err)
		}
	}
	if all-expired >= maxWaiting {
		return errTooManyWaiting
	}
	return b.MCPRecords.ParkRequest(ctx, p)
}
