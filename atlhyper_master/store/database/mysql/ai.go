// MySQL AI Dialect 实现 (AIConversation + AIMessage)
package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiMessageDialect struct{ portable.AIMessageDialect }

// toolResultJSONCleared 清掉原文后的工具结果 JSON：只留调用编号、工具名与是否失败（旧行的键可能是 Go 字段名，两种都认）
var toolResultJSONCleared = `JSON_OBJECT('callId', ` + toolResultText("callId", "CallID") + `, 'name', ` + toolResultText("name", "Name") + `, 'content', '',
		'isError', CASE WHEN JSON_VALID(content) AND COALESCE(JSON_EXTRACT(content, '$.isError'), JSON_EXTRACT(content, '$.IsError')) = TRUE
			THEN CAST('true' AS JSON) ELSE CAST('false' AS JSON) END)`

// toolResultText 取工具结果里的一段文字；不是合法 JSON、没有这一项时为空
func toolResultText(key, oldKey string) string {
	return `CASE WHEN JSON_VALID(content) THEN COALESCE(JSON_UNQUOTE(JSON_EXTRACT(content, '$.` + key + `')), JSON_UNQUOTE(JSON_EXTRACT(content, '$.` + oldKey + `')), '') ELSE '' END`
}

// ClearToolContentBefore 早于 before 的内容档工具结果：清原文（连同图），标「已过保留期」；行保留（工具调用与结果要成对）
func (d *aiMessageDialect) ClearToolContentBefore(before time.Time) (string, []any) {
	return `UPDATE ai_messages SET content = ` + toolResultJSONCleared + `, withheld_reason = 'expired'
		WHERE role = 'tool' AND sensitivity = 'S1' AND withheld_reason = '' AND created_at < ?`, []any{portable.UTCStamp(before)}
}

var _ database.AIMessageDialect = (*aiMessageDialect)(nil)
