// 消息里来自集群、用户输入与模型的文字，写进消息之前怎么处理
package template

import (
	"strings"

	"AtlHyper/atlhyper_master/shared/untrusted"
	"AtlHyper/atlhyper_master/store/database"
)

// outgoingText 消息里的每一段动态文字怎么处理（主体、摘要、方案标题等来自集群、用户输入与模型），与消息的格式：
// 并成一行、看不见的字符去掉、凭据遮掉、太长的截断，免得一段文字看起来像多出来的几行，或把后面的字段与链接挤出消息；发往 Slack 的再转义
func outgoingText(receiverType string) (escape func(string) string, format string) {
	oneLine := func(text string) string { return truncateRunes(untrusted.MessageLine(text), fieldLimit) }
	if receiverType == database.NotifyReceiverSlack {
		return func(text string) string { return escapeSlack(oneLine(text)) }, "markdown"
	}
	return oneLine, "text"
}

// fieldLimit 标题与每个字段最多留多少个字符（模型写的方案标题上限 300）
const fieldLimit = 800

// escapeSlack Slack 文本里 & < > 是控制字符（<!channel>、<链接|文字>），按官方约定转义
func escapeSlack(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}
