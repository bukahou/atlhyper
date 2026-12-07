-- 同一个告警恢复通知发出后短时间内又触发（反复）时合并通知：
-- 策略加三个时长（多久内算反复、反复中的恢复要稳定多久才发、「反复出现」至多多久一条），已有的策略行取出厂值；
-- 告警加这一轮反复的次数、最近一次发「反复出现」的时刻、恢复通知压到何时、这次结束后不再有通知的时刻（旧行为 0 / 空）

-- +goose Up
ALTER TABLE notify_policy ADD COLUMN reoccur_window_seconds INTEGER NOT NULL DEFAULT 3600;
ALTER TABLE notify_policy ADD COLUMN reoccur_settle_seconds INTEGER NOT NULL DEFAULT 1800;
ALTER TABLE notify_policy ADD COLUMN reoccur_notice_interval_seconds INTEGER NOT NULL DEFAULT 1800;
ALTER TABLE alerts ADD COLUMN reoccurrences INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alerts ADD COLUMN reoccur_notified_at TEXT;
ALTER TABLE alerts ADD COLUMN resolve_held_until TEXT;
ALTER TABLE alerts ADD COLUMN settled_at TEXT;

-- +goose Down
ALTER TABLE alerts DROP COLUMN settled_at;
ALTER TABLE alerts DROP COLUMN resolve_held_until;
ALTER TABLE alerts DROP COLUMN reoccur_notified_at;
ALTER TABLE alerts DROP COLUMN reoccurrences;
ALTER TABLE notify_policy DROP COLUMN reoccur_notice_interval_seconds;
ALTER TABLE notify_policy DROP COLUMN reoccur_settle_seconds;
ALTER TABLE notify_policy DROP COLUMN reoccur_window_seconds;
