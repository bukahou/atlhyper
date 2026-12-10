-- 规则建的方案（服务慢而 CPU 不高时建议抓一次协程剖析）记下为什么建（说法代码 + 参数），页面写成话；
-- 抓剖析的方案的结果按剖析的要求者（plan:<方案编号>）现查，给要求者加索引

-- +goose Up
ALTER TABLE action_plans ADD COLUMN reason_json TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_profiles_requested_by ON profiles(requested_by, captured_at);

-- +goose Down
DROP INDEX IF EXISTS idx_profiles_requested_by;
ALTER TABLE action_plans DROP COLUMN reason_json;
