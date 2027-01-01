// Package channels 程序认得哪几种通知渠道：引用了哪一种的包，哪一种就登记上（channel.Register）。
// 按种类取说明、校验、渲染、发送的包都引用本包；加一种，在这里加一行
package channels

import (
	_ "AtlHyper/atlhyper_master/notify/channel/email"
	_ "AtlHyper/atlhyper_master/notify/channel/slack"
)
