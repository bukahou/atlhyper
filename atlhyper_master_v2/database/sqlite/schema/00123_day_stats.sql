-- 按天的统计：更长的历史，由 hour_stats 里那一天的各小时合成一行。
-- 一个集群、一份（part：services 服务 / machines 机器 / sites 网址）、一天（UTC）一行；payload 是压缩过的 JSON（形状见 model_v3/history）。
-- source_rows 是合的那几个小时的 source_rows 之和，hours 是合了几个小时：晚到的、后来补上的会让和变大，变大就重合；变小（小时到期清掉了）不动。
-- scheme 是取法与合法的版本。服务、机器、网址的小时留 90 天、天留 1 年：过了 ClickHouse 的保留期就算不出第二遍，这两张表丢了补不回来。
-- hour_stats 各份留多久不一样，清理按份找：索引换成先份、后时刻。

-- +goose Up
CREATE TABLE day_stats (
	cluster_id  TEXT NOT NULL,
	part        TEXT NOT NULL,
	day         TEXT NOT NULL,
	scheme      INTEGER NOT NULL,
	source_rows INTEGER NOT NULL,
	hours       INTEGER NOT NULL,
	payload     BLOB NOT NULL,
	computed_at TEXT NOT NULL,
	PRIMARY KEY (cluster_id, part, day)
);
DROP INDEX idx_hour_stats_hour;
CREATE INDEX idx_hour_stats_part_hour ON hour_stats (part, hour);

-- +goose Down
DROP INDEX idx_hour_stats_part_hour;
CREATE INDEX idx_hour_stats_hour ON hour_stats (hour);
DROP TABLE day_stats;
