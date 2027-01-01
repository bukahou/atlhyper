-- 接入体检：各集群最近一次的完整结果。Agent 只在内容变了、或每 10 分钟带一次完整结果，其余快照只带时刻与摘要；
-- 主控重启后先用这里的，不必等下一次。一个集群一行，后写的（按自查的时刻）覆盖先写的。

-- +goose Up
CREATE TABLE conformance_reports (
	cluster_id  TEXT PRIMARY KEY,
	checked_at  TEXT NOT NULL,
	report_json TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS conformance_reports;
