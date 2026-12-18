-- 方案记下改的是哪一个对象：target_uid = 对象的 UID（旧版 Agent 不带时为空串）；target_created_at = 对象的创建时间
-- （UID 不在时按它核对，只是弱核对）。建方案时按那时的快照记，批准时按批准那一刻的快照重记；同名删掉重建的对象 UID 不同，
-- 批准、接手、观察、改回去前比对，不是同一个就不下发。改版前的方案两列为空串（没记，按对象是不是建于方案之后判）。

-- +goose Up
ALTER TABLE action_plans ADD COLUMN target_uid TEXT NOT NULL DEFAULT '';
ALTER TABLE action_plans ADD COLUMN target_created_at TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE action_plans DROP COLUMN target_created_at;
ALTER TABLE action_plans DROP COLUMN target_uid;
