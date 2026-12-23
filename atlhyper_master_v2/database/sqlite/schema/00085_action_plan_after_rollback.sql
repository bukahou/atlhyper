-- 方案改回去之后再盯一段的结果：watching（还在盯）/ recovered（改回后恢复了）/ not_recovered（还没恢复）/ unjudged（没法判）。
-- 没改回过的、升级前就已改回的为空串（没盯过）。

-- +goose Up
ALTER TABLE action_plans ADD COLUMN after_rollback TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE action_plans DROP COLUMN after_rollback;
