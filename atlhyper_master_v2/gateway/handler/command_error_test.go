package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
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
