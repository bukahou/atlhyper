// SQLite AI Dialect 实现 (AIConversation + AIMessage)
package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiMessageDialect struct{ portable.AIMessageDialect }

// toolResultJSONCleared 清掉原文后的工具结果 JSON：只留调用编号、工具名与是否失败（旧行的键可能是 Go 字段名，两种都认）
const toolResultJSONCleared = `json_object(
		'callId', CASE WHEN json_valid(content) AND json_type(content) = 'object'
			THEN COALESCE(json_extract(content, '$.callId'), json_extract(content, '$.CallID'), '') ELSE '' END,
		'name', CASE WHEN json_valid(content) AND json_type(content) = 'object'
			THEN COALESCE(json_extract(content, '$.name'), json_extract(content, '$.Name'), '') ELSE '' END,
		'content', '',
		'isError', json(CASE WHEN json_valid(content) AND json_type(content) = 'object'
			AND COALESCE(json_extract(content, '$.isError'), json_extract(content, '$.IsError'), 0) THEN 'true' ELSE 'false' END))`

// ClearToolContentBefore 早于 before 的内容档工具结果：清原文（连同图），标「已过保留期」；行保留（工具调用与结果要成对）
func (d *aiMessageDialect) ClearToolContentBefore(before time.Time) (string, []any) {
	return `UPDATE ai_messages SET content = ` + toolResultJSONCleared + `, withheld_reason = 'expired'
		WHERE role = 'tool' AND sensitivity = 'S1' AND withheld_reason = '' AND created_at < ?`, []any{portable.UTCStamp(before)}
}

var _ database.AIMessageDialect = (*aiMessageDialect)(nil)
