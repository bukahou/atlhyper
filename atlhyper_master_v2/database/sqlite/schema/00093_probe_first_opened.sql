-- 每个对外域名第一次从外面打开成功（2xx 或 3xx）的时刻，记一次，之后不变（只会往更早改）。
-- 没人填过检查地址的域名靠它分清两种 4xx：从来没打开成功过的（接口类服务的首页本来就回 404，不知道好不好），
-- 和以前打得开、现在变成 4xx 的（路由丢了多半是 404，算没打开）。探测的历史只留几天，光看历史会把后一种忘掉。

-- +goose Up
CREATE TABLE probe_first_opened (
	cluster_id TEXT NOT NULL,
	host       TEXT NOT NULL,
	opened_at  TEXT NOT NULL,
	PRIMARY KEY (cluster_id, host)
);

-- +goose Down
DROP TABLE IF EXISTS probe_first_opened;
