-- 复盘标「不需要」的原因码：AtlHyper 自己标的写原因（short_self_recovered = 累计异常很短、没人认领、没执行过方案、自己恢复）；
-- 人标的、有稿的、确认的为空串。已有的行读出来为空串（照旧，不补）。

-- +goose Up
ALTER TABLE incident_postmortems ADD COLUMN skip_reason TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE incident_postmortems DROP COLUMN skip_reason;
