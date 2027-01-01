-- 一种错误多一项「调的是谁」（出错的是调用别人的那一段时：被调方），按它与服务、类型、操作一起分组；
-- 收请求一侧的种类为空串

-- +goose Up
ALTER TABLE error_groups ADD COLUMN peer TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE error_groups DROP COLUMN peer;
