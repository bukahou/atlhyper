-- 事件记下「出了什么事」：最近一次与最重一次的那几样（aiops.HappenedRecord 的 JSON），页面照它写；以前的事件为空串，按证据写

-- +goose Up
ALTER TABLE aiops_incidents ADD COLUMN happened TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE aiops_incidents DROP COLUMN happened;
