-- 系统自带检测的开关（和平时比、容器出问题、Agent 失联）。没有这一行 = 开着。

-- +goose Up
CREATE TABLE notify_detectors (
	key        TEXT PRIMARY KEY,
	enabled    INTEGER NOT NULL,
	updated_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS notify_detectors;
