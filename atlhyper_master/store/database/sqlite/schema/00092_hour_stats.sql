-- 按整点小时算好的统计：长的时间范围（1 天、7 天）由已经过去的小时合出来，不必每次让 ClickHouse 把整段重扫一遍。
-- 一个集群、一份（part：services 服务 / operations 接口 / calls 调用 / logs 日志）、一个整点一行。
-- payload 是压缩过的 JSON（形状见 hourstats 包）；空 = 这一小时没有数据。
-- source_rows 是算的时候 ClickHouse 里这一小时一共多少行：之后核对个数，不同就重算（晚到的数据、过了保留期的）。
-- scheme 是取法的版本：与程序现在的不同就重算。整张表丢了也只是慢一阵，后台会重新备齐。
-- 大小跟 ClickHouse 的保留期走，不会一直长：约 200 个接口的集群，7 天约 5 MB；超过 31 天的由每小时的清理删掉。

-- +goose Up
CREATE TABLE hour_stats (
	cluster_id  TEXT NOT NULL,
	part        TEXT NOT NULL,
	hour        TEXT NOT NULL,
	scheme      INTEGER NOT NULL,
	source_rows INTEGER NOT NULL,
	payload     BLOB NOT NULL,
	computed_at TEXT NOT NULL,
	PRIMARY KEY (cluster_id, part, hour)
);
CREATE INDEX idx_hour_stats_hour ON hour_stats (hour);

-- +goose Down
DROP TABLE IF EXISTS hour_stats;
