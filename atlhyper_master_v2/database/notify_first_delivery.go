package database

import (
	"context"
	"time"
)

// NotifyDeliveryLister 只读送达记录（NotifyDeliveryRepository 满足）
type NotifyDeliveryLister interface {
	List(ctx context.Context, opts NotifyDeliveryQueryOpts) ([]*NotifyDelivery, error)
}

// FirstDeliveredAt 这个指纹最早一条发送成功的送达记录的时间（发送成功时记下的 UpdatedAt）；没有为零值
func FirstDeliveredAt(ctx context.Context, repo NotifyDeliveryLister, fingerprint string) (time.Time, error) {
	list, err := repo.List(ctx, NotifyDeliveryQueryOpts{Fingerprint: fingerprint, Status: NotifyDeliverySuccess})
	if err != nil {
		return time.Time{}, err
	}
	var first time.Time
	for _, d := range list {
		if first.IsZero() || d.UpdatedAt.Before(first) {
			first = d.UpdatedAt
		}
	}
	return first, nil
}
