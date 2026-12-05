-- 一种错误多一项「类别」：调用方的问题（4xx、AI 调工具被退回等）为 client，服务端的为空串；按它与服务、类型、操作、对端一起分组

-- +goose Up
ALTER TABLE error_groups ADD COLUMN class TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE error_groups DROP COLUMN class;
