-- 总览最上面「还有几样数据没收到」那一条，每个人可以对其中几样说「先不管」：记在账号上，换一台电脑也不再出现。
-- 一样一行：以后缺了别的，那一样照样提醒。

-- +goose Up
CREATE TABLE environment_dismissals (
	user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	cluster_id   TEXT NOT NULL,
	item         TEXT NOT NULL,
	dismissed_at TEXT NOT NULL,
	PRIMARY KEY (user_id, cluster_id, item)
);

-- +goose Down
DROP TABLE environment_dismissals;
