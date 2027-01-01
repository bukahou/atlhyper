-- 维护时段：人事先设好的、预期会断的时段。时段里新出的问题照样记成事件，但按计划内的中断处理。
--
-- kind：once = 一次性，用 starts_at / ends_at（其余列为空）；weekly = 每周，用 weekdays / start_time / duration_minutes / time_zone。
-- weekdays：JSON 数组，0 = 周日 … 6 = 周六；start_time：当地时刻 HH:MM，和 time_zone（IANA 时区名）一起才是一个时刻。
-- cluster_id / namespace / subject：范围，空串 = 不限。编号不复用：事件记着自己当初按哪一条算的。

-- +goose Up
CREATE TABLE maintenance_windows (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	cluster_id TEXT NOT NULL DEFAULT '',
	namespace TEXT NOT NULL DEFAULT '',
	subject TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL CHECK (kind IN ('once', 'weekly')),
	starts_at TEXT,
	ends_at TEXT,
	weekdays TEXT NOT NULL DEFAULT '[]',
	start_time TEXT NOT NULL DEFAULT '',
	duration_minutes INTEGER NOT NULL DEFAULT 0,
	time_zone TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL,
	created_by TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	CHECK (kind != 'once' OR (starts_at IS NOT NULL AND ends_at IS NOT NULL AND starts_at < ends_at)),
	CHECK (kind != 'weekly' OR (weekdays != '[]' AND start_time != '' AND duration_minutes > 0 AND time_zone != ''))
);

-- +goose Down
DROP TABLE maintenance_windows;
