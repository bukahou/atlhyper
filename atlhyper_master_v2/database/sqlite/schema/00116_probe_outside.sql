-- 探测是从集群里面打自己的对外域名的。路由器不支持从里面绕回来时，里面一直连不上，从外面访问却是好的。
--
-- probe_first_answered：每个对外域名第一次有回应的时刻（哪怕是 4xx、5xx）。有过回应说明从里面到得了它，之后连不上就是真的坏了；
-- 接口类服务的首页本来就回 404，光看 probe_first_opened 分不出来。
-- probe_outside_confirmed：有人从外面打开试过、确认打得开的。确认过的不再报「从外面打不开」；从里面又打得开过一次，这一条就删掉，之后照常判。

-- +goose Up
CREATE TABLE probe_first_answered (
	cluster_id  TEXT NOT NULL,
	host        TEXT NOT NULL,
	answered_at TEXT NOT NULL,
	PRIMARY KEY (cluster_id, host)
);
CREATE TABLE probe_outside_confirmed (
	cluster_id   TEXT NOT NULL,
	host         TEXT NOT NULL,
	confirmed_by TEXT NOT NULL,
	confirmed_at TEXT NOT NULL,
	PRIMARY KEY (cluster_id, host)
);

-- +goose Down
DROP TABLE probe_outside_confirmed;
DROP TABLE probe_first_answered;
