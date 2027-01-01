-- 从网页更新外面的机器上的程序：每台机器最近的一次（在等的、正在做的、做完的都在这里，主控重启之后接着看）
-- machine_auto_update 哪几个集群开着「主控升级之后，机器自己一台一台换」；没有这一行就是关着

-- +goose Up
CREATE TABLE machine_updates (
	machine_id   TEXT PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
	id           TEXT NOT NULL,
	version      TEXT NOT NULL,
	from_version TEXT NOT NULL,
	asked_by     TEXT NOT NULL,
	asked_at     TEXT NOT NULL,
	phase        TEXT NOT NULL,
	phase_at     TEXT NOT NULL,
	reason       TEXT NOT NULL DEFAULT ''
);
CREATE TABLE machine_auto_update (
	cluster_id TEXT PRIMARY KEY
);

-- +goose Down
DROP TABLE machine_auto_update;
DROP TABLE machine_updates;
