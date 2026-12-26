-- 事件的开始、结束是不是按真的坏着的那一段记的：1 = 是（看不出来时才按发现的时刻）；
-- 0 = 以前的事件，记的是发现与风险回落的时刻，故障链照旧从曲线上找坏着的那一段

-- +goose Up
ALTER TABLE aiops_incidents ADD COLUMN times_real INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE aiops_incidents DROP COLUMN times_real;
