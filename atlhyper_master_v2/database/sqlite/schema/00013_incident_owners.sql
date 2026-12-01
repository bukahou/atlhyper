-- 事件的处理人（A3）：谁认领了这起事件。认领、转交、放手另记进事件时间线。
-- 单独一张表：处理人是处理流程上的事，不进检测写入的事件表。

-- +goose Up
CREATE TABLE incident_owners (
	incident_id TEXT PRIMARY KEY,
	user_id     INTEGER NOT NULL,
	name        TEXT NOT NULL,
	claimed_at  TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS incident_owners;
