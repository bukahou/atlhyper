-- 事件记下是不是计划内的中断（事先就知道会断的：策略只能停旧起新的发布……）。
--
-- expected_kind：'' = 不是计划内的；rollout = 发布时注定的中断；window = 维护时段。
-- expected_ref：来源自己认的编号；expected_label：给人看的名字；expected_until：到这一刻还没恢复就转成正常故障；
-- expected_overdue_at：转成正常故障的时刻（NULL = 没转过；有值的按正常故障算）。已有的事件都不是计划内的。

-- +goose Up
ALTER TABLE aiops_incidents ADD COLUMN expected_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE aiops_incidents ADD COLUMN expected_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE aiops_incidents ADD COLUMN expected_label TEXT NOT NULL DEFAULT '';
ALTER TABLE aiops_incidents ADD COLUMN expected_until TEXT;
ALTER TABLE aiops_incidents ADD COLUMN expected_overdue_at TEXT;

-- +goose Down
ALTER TABLE aiops_incidents DROP COLUMN expected_overdue_at;
ALTER TABLE aiops_incidents DROP COLUMN expected_until;
ALTER TABLE aiops_incidents DROP COLUMN expected_label;
ALTER TABLE aiops_incidents DROP COLUMN expected_ref;
ALTER TABLE aiops_incidents DROP COLUMN expected_kind;
