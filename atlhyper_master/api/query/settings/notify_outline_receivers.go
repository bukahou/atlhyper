// 「现在会通知什么」里的接收人：现在收不收得到、差在哪里，最近一次发给了谁
package settings

import (
	"errors"

	"AtlHyper/atlhyper_master/api/convert"
	"AtlHyper/atlhyper_master/notify/channel"
	_ "AtlHyper/atlhyper_master/notify/channel/channels" // 登记各种通知渠道
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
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
	if err == nil {
		return ""
	}
	if missing := (*channel.MissingConfig)(nil); errors.As(err, &missing) {
		return missing.State
	}
	return model.NotifyReceiverUnsupported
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
