package command

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/command"
)

var (
	// errClickHouseNotConfigured 没有配置 ClickHouse 时，查询类指令无法执行
	errClickHouseNotConfigured = errors.New("ClickHouse not configured")
	// errInvalidParams 指令参数格式或取值不合法
	errInvalidParams = errors.New("invalid params")
)

// resultCode 把执行错误归到 Result.Code 的类别：按错误的类型与链判断，⛔ 不看错误文字
func resultCode(err error) string {
	var dnsErr *net.DNSError
	var netErr net.Error
	var statusErr *apiStatusError
	switch {
	case errors.Is(err, sdk.ErrWriteUnverified): // 先于超时、连接错误：它把原来的错误也包在里面
		return command.CodeWriteUnverified
	case errors.Is(err, sdk.ErrTargetReplaced):
		return command.CodeTargetReplaced
	case errors.Is(err, sdk.ErrTargetChanged):
		return command.CodeTargetChanged
	case errors.Is(err, sdk.ErrSidecarNotEditable):
		return command.CodeRejected
	case errors.As(err, &statusErr):
		return statusErr.code()
	case apierrors.IsNotFound(err), errors.Is(err, repository.ErrTraceNotFound):
		return command.CodeNotFound
	case errors.Is(err, errClickHouseNotConfigured):
		return command.CodeNotConfigured
	case errors.Is(err, errOwnCredentials):
		return command.CodeWithheld
	case errors.Is(err, errOwnWorkload):
		return command.CodeOwnWorkload
	case errors.Is(err, errInvalidParams):
		return command.CodeInvalidParams
	case errors.Is(err, errNoProfilePort):
		return command.CodeNotConfigured
	case apierrors.IsForbidden(err):
		return command.CodeForbidden
	case errors.Is(err, context.DeadlineExceeded):
		return command.CodeTimeout
	case errors.As(err, &dnsErr):
		if dnsErr.IsTimeout {
			return command.CodeTimeout
		}
		return command.CodeUnavailable
	case errors.Is(err, syscall.ECONNREFUSED):
		return command.CodeUnavailable
	case errors.As(err, &netErr) && netErr.Timeout():
		return command.CodeTimeout
	}
	return command.CodeFailed
}

// apiStatusError 动态查询时 K8s API 回了 4xx / 5xx：按状态码归类
type apiStatusError struct {
	status int
	body   string
}

func (e *apiStatusError) Error() string {
	return fmt.Sprintf("API returned status %d: %s", e.status, e.body)
}

// code 按 HTTP 状态码归类（⛔ 不看正文）
func (e *apiStatusError) code() string {
	switch e.status {
	case http.StatusNotFound:
		return command.CodeNotFound
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return command.CodeInvalidParams
	case http.StatusUnauthorized, http.StatusForbidden:
		return command.CodeForbidden
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return command.CodeTimeout
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return command.CodeUnavailable
	}
	return command.CodeFailed
}
