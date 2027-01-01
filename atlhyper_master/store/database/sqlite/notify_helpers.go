// 通知各表共用的列编解码：集合按 JSON 存（时间列见 stamp_columns.go）
package sqlite

import "AtlHyper/atlhyper_master/store/database"

// 各通知方言的取得方法（方言本身没有状态）
func (d *Dialect) NotifyPolicy() database.NotifyPolicyDialect { return &notifyPolicyDialect{} }

func (d *Dialect) NotifyAlert() database.NotifyAlertDialect { return &notifyAlertDialect{} }

func (d *Dialect) NotifyDelivery() database.NotifyDeliveryDialect { return &notifyDeliveryDialect{} }

func (d *Dialect) NotifyReceiver() database.NotifyReceiverDialect { return &notifyReceiverDialect{} }

func (d *Dialect) NotifySMTP() database.NotifySMTPDialect { return &notifySMTPDialect{} }
