-- 错误分组的异常类型也认同一段日志记录里的（apm.ErrorGroupScheme 第 5 版）：以前异常类型为空的那一种，按日志里的异常类型分成几种。
-- split_from 记分出来的那一种在拆之前（异常类型为空时）的指纹：新的一种第一次出现时按它继承拆之前那一行的第一次出现与已知标记，
-- 打开拆之前那一种时按它列出分成了哪几种。不是分出来的（异常类型来自 span 事件、或本来就为空）为空串，加这一列之前记下的行也是空串。

-- +goose Up
ALTER TABLE error_groups ADD COLUMN split_from TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_error_groups_split_from ON error_groups(cluster_id, split_from);

-- +goose Down
DROP INDEX IF EXISTS idx_error_groups_split_from;
ALTER TABLE error_groups DROP COLUMN split_from;
