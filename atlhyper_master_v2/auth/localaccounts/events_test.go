package localaccounts

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/audit"

	"AtlHyper/common/logger"
)

// 来源地址只写本机输出，不跟着导出的日志出去；提交上来的登录名两边都不写。对照：账号编号、事件名、说明两边都有
func TestObserve_SourceStaysLocal(t *testing.T) {
	var local, exported bytes.Buffer
	logger.Init(logger.Config{Level: "info", Format: "text", Output: &local})
	logger.SetExport(slog.NewTextHandler(&exported, nil))
	t.Cleanup(func() {
		logger.SetExport(nil)
		logger.Init(logger.Config{Level: "info", Format: "text"})
	})

	observe(context.Background(), audit.Event{
		Kind: audit.LoginIPBlocked, UserID: "7", Source: "203.0.113.7", Dimension: "source", Detail: "wrong too often", Attempted: "typed in the wrong box",
	})

	for name, out := range map[string]string{"本机输出": local.String(), "导出": exported.String()} {
		for _, want := range []string{"user_id=7", string(audit.LoginIPBlocked), "wrong too often"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s里应当有 %q：%s", name, want, out)
			}
		}
		if strings.Contains(out, "typed in the wrong box") {
			t.Errorf("%s里不该有提交上来的登录名：%s", name, out)
		}
	}
	if !strings.Contains(local.String(), "203.0.113.7") {
		t.Errorf("本机输出要写来源地址：%s", local.String())
	}
	if strings.Contains(exported.String(), "203.0.113.7") {
		t.Errorf("导出的日志不带来源地址：%s", exported.String())
	}
}
