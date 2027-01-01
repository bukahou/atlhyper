-- 复盘（A4）：一起事件一行。没有这一行时按严重度推出默认状态（不为读而写）；
-- 四个时间平时现算，确认时存一份（之后送达记录过了保留期也不变）。

-- +goose Up
CREATE TABLE incident_postmortems (
	incident_id   TEXT PRIMARY KEY,
	cluster_id    TEXT NOT NULL,
	status        TEXT NOT NULL,
	times_json    TEXT NOT NULL DEFAULT '',
	sections_json TEXT NOT NULL DEFAULT '{}',
	items_json    TEXT NOT NULL DEFAULT '[]',
	draft_model   TEXT NOT NULL DEFAULT '',
	drafted_at    TEXT NOT NULL DEFAULT '',
	draft_error   TEXT NOT NULL DEFAULT '',
	updated_at    TEXT NOT NULL,
	confirmed_by  TEXT NOT NULL DEFAULT '',
	confirmed_at  TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE IF EXISTS incident_postmortems;
