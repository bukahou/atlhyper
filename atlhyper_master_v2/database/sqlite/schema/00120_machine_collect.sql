-- 外面的机器上收什么（JSON）：系统日志到哪一级、Docker、另外的日志文件。以前登记的只收指标
-- installed：那台机器上装的是哪一份、哪些读不了（安装脚本送回来的，JSON）；还没送回来过为空串

-- +goose Up
ALTER TABLE machines ADD COLUMN collect TEXT NOT NULL DEFAULT '{"logs":"off","docker":false,"files":[]}';
ALTER TABLE machines ADD COLUMN installed TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE machines DROP COLUMN installed;
ALTER TABLE machines DROP COLUMN collect;
