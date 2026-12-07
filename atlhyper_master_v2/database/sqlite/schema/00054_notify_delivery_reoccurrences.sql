-- 送达记录加「这一轮反复的第几次」（种类为反复出现时写，其余为 0；已有的记录为 0，读出来是没有这个数）

-- +goose Up
ALTER TABLE notify_deliveries ADD COLUMN reoccurrences INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE notify_deliveries DROP COLUMN reoccurrences;
