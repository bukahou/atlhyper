// atlhyper_master_v2/service/query/notify_outline_receivers.go
// 「现在会通知什么」里的接收人：现在收不收得到、差在哪里，最近一次发给了谁
package query

import (
	"errors"

	"AtlHyper/atlhyper_master/notify/notifier/channel"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/model/convert"
)

// receiverStates 每个接收人现在收不收得到。配没配齐问的是真正发送时用的那一个（channel.NewReceiverNotifier）
func receiverStates(receivers []*database.NotifyReceiver, smtp *database.NotifySMTP, latest []*database.NotifyDelivery) map[int64]model.NotifyOutlineReceiver {
	failed := map[int64]bool{}
	for _, d := range latest {
		failed[d.ReceiverID] = d.Status == database.NotifyDeliveryFailed || d.Status == database.NotifyDeliveryAbandoned
	}
	states := make(map[int64]model.NotifyOutlineReceiver, len(receivers))
	for _, r := range receivers {
		ref := convert.NotifyReceiverRef(r)
		state := model.NotifyOutlineReceiver{ID: ref.ID, Name: ref.Name, Type: ref.Type, Problem: receiverProblem(r, smtp)}
		state.Gets = state.Problem == ""
		if state.Gets && failed[r.ID] {
			state.Problem = model.NotifyReceiverLastFailed
		}
		states[r.ID] = state
	}
	return states
}

func receiverProblem(r *database.NotifyReceiver, smtp *database.NotifySMTP) string {
	if !r.Enabled {
		return model.NotifyReceiverDisabled
	}
	_, err := channel.NewReceiverNotifier(r, smtp)
	switch {
	case err == nil:
		return ""
	case errors.Is(err, channel.ErrWebhookMissing):
		return model.NotifyReceiverNoWebhook
	case errors.Is(err, channel.ErrRecipientsMissing):
		return model.NotifyReceiverNoRecipients
	case errors.Is(err, channel.ErrSMTPNotConfigured):
		return model.NotifyReceiverNoSMTP
	default:
		return model.NotifyReceiverUnsupported
	}
}

func latestDelivery(rows []*database.NotifyDelivery) *database.NotifyDelivery {
	var last *database.NotifyDelivery
	for _, d := range rows {
		if d.ReceiverID != 0 && (last == nil || d.CreatedAt.After(last.CreatedAt)) {
			last = d
		}
	}
	return last
}
