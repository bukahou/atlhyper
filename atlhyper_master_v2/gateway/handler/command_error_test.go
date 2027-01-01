package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

func TestWriteCommandError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"参数不合法", fmt.Errorf("%w: replicas is required", model.ErrInvalidCommand), http.StatusBadRequest},
		{"来源不在名单", fmt.Errorf("%w: %w", model.ErrInvalidCommand, command.ErrActionNotPermitted), http.StatusBadRequest},
		{"集群不在线", fmt.Errorf("%w: c9", model.ErrClusterOffline), http.StatusServiceUnavailable},
		{"入队失败", fmt.Errorf("%w: full", model.ErrEnqueueFailed), http.StatusServiceUnavailable},
		{"历史写不进没下发", fmt.Errorf("%w: disk I/O error", model.ErrHistoryNotRecorded), http.StatusServiceUnavailable},
		{"等待超时", fmt.Errorf("wait command x: %w", context.DeadlineExceeded), http.StatusGatewayTimeout},
		{"其他错误", errors.New("boom"), http.StatusInternalServerError},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			WriteCommandError(rec, c.err)
			if rec.Code != c.want {
				t.Errorf("status = %d, want %d", rec.Code, c.want)
			}
		})
	}
}

// 历史写不进、写指令没下发：503 + history_unavailable（页面按代码说「没下发」，不看文案）
func TestWriteCommandError_HistoryNotRecordedCode(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteCommandError(rec, fmt.Errorf("%w: disk I/O error", model.ErrHistoryNotRecorded))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"code":"history_unavailable"`) {
		t.Errorf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// 排着的观测查询满了（下发前就拒绝，没有入队）：429 rate_limited，Retry-After 给秒数，页面按代码说「稍后再试」
func TestWriteCommandError_QueryBacklogFull(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteCommandError(rec, fmt.Errorf("%w: %w", model.ErrEnqueueFailed, mq.ErrQueryBacklogFull))
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), `"code":"rate_limited"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got, want := rec.Header().Get("Retry-After"), strconv.Itoa(int(mq.QueryBacklogRetryAfter/time.Second)); got != want {
		t.Errorf("Retry-After = %q, want %q", got, want)
	}
	// 阳性对照：别的入队失败仍是 503
	rec = httptest.NewRecorder()
	WriteCommandError(rec, fmt.Errorf("%w: %w", model.ErrEnqueueFailed, mq.ErrQueueFull))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "" {
		t.Errorf("队列满：status=%d Retry-After=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
}
