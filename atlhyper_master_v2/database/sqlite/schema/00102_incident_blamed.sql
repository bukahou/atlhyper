-- 事件多出来的时间或失败，大半花在哪一个数据库、集群外面的地址上（aiops.DependencyBlame 的 JSON）；看不出、以前的事件为空串

-- +goose Up
ALTER TABLE aiops_incidents ADD COLUMN blamed TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE aiops_incidents DROP COLUMN blamed;
