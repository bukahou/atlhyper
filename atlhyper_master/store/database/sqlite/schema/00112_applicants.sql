-- 第一次用外部账号登录的人要管理员批准才进得来。users.status 多两种取值：2 = 等批准，3 = 没通过（原来只有 0 停用、1 启用）；
-- 已有的账号都算批准过，一行不动。

-- +goose Up
-- 还没进得来的人最近一次来登录是什么时候；成员不记（看 last_login_at）
ALTER TABLE users ADD COLUMN last_attempt_at TEXT;

-- 预先批准的邮箱：上游说验证过这个邮箱的人第一次来直接是启用、这一级，用过就从这里去掉
CREATE TABLE preapproved_emails (
	email       TEXT PRIMARY KEY,         -- 一律小写
	role        INTEGER NOT NULL CHECK (role BETWEEN 1 AND 3),
	added_by_id INTEGER NOT NULL,         -- 谁加的；那个账号之后可以被删
	added_by    TEXT NOT NULL,
	created_at  TEXT NOT NULL
);

-- +goose Down
-- 旧版只认 0 与 1：还没进得来的人连同外部身份一起删，再来时按旧版的规矩从头来
DELETE FROM user_identities WHERE user_id IN (SELECT id FROM users WHERE status IN (2, 3));
DELETE FROM users WHERE status IN (2, 3);
DROP TABLE preapproved_emails;
ALTER TABLE users DROP COLUMN last_attempt_at;
