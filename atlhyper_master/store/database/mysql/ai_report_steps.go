package mysql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

// ClearStepContent 早于 before 的报告：调查步骤里内容档的结果摘要清空、加「已过保留期」的占位，其余原样。
// 取出来改完再写回：按原顺序重建一段 JSON 数组，MySQL 没有保证次序的写法。调查步骤写下之后只有这里会改，不用先锁
func (d *aiReportDialect) ClearStepContent(ctx context.Context, on database.Queryer, before time.Time) (int64, error) {
	ids, err := reportsWithContent(ctx, on, before)
	if err != nil {
		return 0, err
	}
	var changed int64
	for _, id := range ids { // 一份一份取：一份可能有几 MB
		var steps string
		err := on.QueryRowContext(ctx, `SELECT investigation_steps FROM ai_reports WHERE id = ?`, id).Scan(&steps)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return changed, err
		}
		cleared, expired := expireStepContent(steps)
		if !expired {
			continue
		}
		if _, err := on.ExecContext(ctx, `UPDATE ai_reports SET investigation_steps = ? WHERE id = ?`, cleared, id); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}

// reportsWithContent 早于 before、调查步骤里有内容档的报告（清过的也在内：档次还写着）
func reportsWithContent(ctx context.Context, on database.Queryer, before time.Time) (ids []int64, err error) {
	rows, err := on.QueryContext(ctx, `SELECT id FROM ai_reports WHERE created_at < ? AND investigation_steps LIKE '%"S1"%' ORDER BY id`, portable.UTCStamp(before))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// fields 一个 JSON 对象，没动的项原样留着
type fields map[string]json.RawMessage

// readFields 不是 JSON 对象时为空
func readFields(raw json.RawMessage) (read fields) {
	if json.Unmarshal(raw, &read) != nil {
		return nil
	}
	return read
}

// expireStepContent 一份报告的调查步骤里，内容档、摘要还在、没标占位的调用：摘要清空、加占位。
// 不是步骤的样子的（不是数组、某一轮不是对象、某次调用不是对象）原样
func expireStepContent(steps string) (cleared string, expired bool) {
	var rounds []json.RawMessage
	if json.Unmarshal([]byte(steps), &rounds) != nil {
		return steps, false
	}
	for i, raw := range rounds {
		round := readFields(raw)
		var calls []json.RawMessage
		if json.Unmarshal(round["toolCalls"], &calls) != nil {
			continue
		}
		touched := false
		for j, rawCall := range calls {
			if call := readFields(rawCall); holdsContent(call) {
				label := call["label"]
				if label == nil || bytes.Equal(label, []byte("null")) {
					label = json.RawMessage(`""`)
				}
				call["resultSummary"] = json.RawMessage(`""`)
				call["withheld"] = encode(fields{"reason": json.RawMessage(`"expired"`), "label": label})
				calls[j], touched = encode(call), true
			}
		}
		if touched {
			round["toolCalls"] = encode(calls)
			rounds[i], expired = encode(round), true
		}
	}
	if !expired {
		return steps, false
	}
	return string(encode(rounds)), true
}

// holdsContent 内容档、摘要还在、没标占位的一次调用
func holdsContent(call fields) bool {
	var sensitivity, summary string
	if json.Unmarshal(readFields(call["access"])["sensitivity"], &sensitivity) != nil || json.Unmarshal(call["resultSummary"], &summary) != nil {
		return false
	}
	_, marked := call["withheld"]
	return sensitivity == "S1" && summary != "" && !marked
}

// encode 里面都是已经读得懂的 JSON，不会失败
func encode(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}
