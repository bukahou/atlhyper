-- 不在 K8s 里的机器上看着的东西：一个脚本（systemd 定时器、cron 的）、一个容器。看到过的留着，重启主控之后还说得出平时怎样
-- state 是这一种自己的记录（JSON），由各自的包读写；quiet = 有人让它不提醒

-- +goose Up
CREATE TABLE machine_items (
	machine_id TEXT NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
	kind       TEXT NOT NULL,
	name       TEXT NOT NULL,
	owner      TEXT NOT NULL,
	quiet      INTEGER NOT NULL DEFAULT 0 CHECK (quiet IN (0, 1)),
	seen_at    TEXT NOT NULL,
	state      TEXT NOT NULL DEFAULT '{}',
	PRIMARY KEY (machine_id, kind, name, owner)
);

-- +goose Down
DROP TABLE machine_items;
