package localaccounts

import (
	"context"
	"log/slog"

	"github.com/bukahou/akasha/pkg/idp/audit"

	"AtlHyper/common/logger"
)

// observe 内核的每一件事写一行日志（会被并发调用）。谁对谁：user_id 是那个账号，actor_id 是动手的管理员。
//
// ⛔ 不写 Attempted（提交上来的登录名）：常有人把口令填进登录名那一格。Detail 是内核给的说明，不含口令与码
func observe(ctx context.Context, e audit.Event) {
	attrs := []any{"event", string(e.Kind), "user_id", string(e.UserID)}
	for _, a := range []struct{ key, value string }{
		{"actor_id", string(e.Actor)}, {"method", e.Method}, {"reason", e.Reason}, {"dimension", e.Dimension}, {logger.KeyClientAddress, e.Source}, {"detail", e.Detail},
	} {
		if a.value != "" {
			attrs = append(attrs, a.key, a.value)
		}
	}
	if e.Count != 0 {
		attrs = append(attrs, "count", e.Count)
	}
	log.Slog().Log(ctx, levelOf(e.Kind), "本地账号", attrs...)
}

// levelOf 要有人看的写 WARN：防护没生效的（Degraded），与另几种没做成的
func levelOf(kind audit.Kind) slog.Level {
	if kind.Degraded() {
		return slog.LevelWarn
	}
	switch kind {
	case audit.PasswordRevokeFailed, audit.AccountDeletionFailed, audit.VerificationConsumeFailed, audit.PasswordHashBusy, audit.PasswordRehashFailed,
		audit.LoginLocked, audit.LoginIPBlocked, audit.PasswordStoredParamsRejected, audit.VerificationSendFailed:
		return slog.LevelWarn
	case audit.NotifySkipped, audit.PasswordRehashed: // 它的通知我们不寄（见 accountmail.SendMessage），每件事都会「跳过通知」；换算法是正常的
		return slog.LevelDebug
	}
	return slog.LevelInfo
}
