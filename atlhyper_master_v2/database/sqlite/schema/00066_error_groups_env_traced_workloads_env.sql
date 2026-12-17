-- 错误分组加命名空间与环境（apm.ErrorGroupScheme 第 4 版）：同名服务在几个命名空间 / 环境里的同一种错误分成几种，指纹跟着变。
-- legacy_fingerprint 记去掉命名空间与环境的旧指纹：新的一种第一次出现时按它继承分法改之前那一行的第一次出现与已知标记，
-- 盯着旧指纹的告警条件按它认出现在分成的几种。加这一列之前记下的行为空串（它们自己的指纹就是旧指纹）。

-- +goose Up
ALTER TABLE error_groups ADD COLUMN environment TEXT NOT NULL DEFAULT '';
ALTER TABLE error_groups ADD COLUMN legacy_fingerprint TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_error_groups_legacy ON error_groups(cluster_id, legacy_fingerprint);

-- +goose Down
DROP INDEX IF EXISTS idx_error_groups_legacy;
ALTER TABLE error_groups DROP COLUMN legacy_fingerprint;
ALTER TABLE error_groups DROP COLUMN environment;
