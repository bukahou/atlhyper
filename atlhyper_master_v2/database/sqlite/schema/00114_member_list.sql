-- 人的账号就是成员名单：一行一个人，邮箱是钥匙（一律小写，人与人之间不重复）。管理员加的一行还没注册（registered_at 空、本地、没有口令），
-- 本人设口令，或第一次用外部账号登录时占住它。上游给的邮箱另放一列，每次登录拿它和名单上的比。
-- 不再有「等批准」「没有通过」两种状态，与预先批准的邮箱。
--
-- 同第 109 版一样重建 users，也要在不检查外键的连接上执行（migrations.go 的 foreignKeysOffVersions），开头核对一次，检查着外键就不往下走。

-- +goose Up
CREATE TEMP TABLE members_rebuild (
	what   TEXT PRIMARY KEY,
	before INTEGER NOT NULL,
	after  INTEGER,
	CHECK (after IS NULL OR after = before)
);
-- 检查着外键时停在这里：0 = 没在检查
INSERT INTO members_rebuild (what, before, after) SELECT 'foreign_keys', 0, foreign_keys FROM pragma_foreign_keys;

-- 等批准的（2）、没有通过的（3）还不是成员：连同外部身份删掉，进得来进不来以后只看名单。不检查外键时级联不起作用，逐张表删
DELETE FROM user_identities WHERE user_id IN (SELECT id FROM users WHERE kind = 'social' AND status IN (2, 3));
DELETE FROM auth_refresh_tokens WHERE session_id IN (SELECT s.id FROM auth_sessions s JOIN users u ON u.id = s.user_id WHERE u.kind = 'social' AND u.status IN (2, 3));
DELETE FROM auth_sessions WHERE user_id IN (SELECT id FROM users WHERE kind = 'social' AND status IN (2, 3));
DELETE FROM users WHERE kind = 'social' AND status IN (2, 3);

INSERT INTO members_rebuild (what, before) SELECT 'users', COUNT(*) FROM users;
INSERT INTO members_rebuild (what, before) SELECT 'user_identities', COUNT(*) FROM user_identities;
INSERT INTO members_rebuild (what, before) SELECT 'api_tokens', COUNT(*) FROM api_tokens;
INSERT INTO members_rebuild (what, before) SELECT 'auth_sessions', COUNT(*) FROM auth_sessions;
INSERT INTO members_rebuild (what, before) SELECT 'auth_refresh_tokens', COUNT(*) FROM auth_refresh_tokens;
INSERT INTO members_rebuild (what, before) SELECT 'orphans', COUNT(*) FROM pragma_foreign_key_check WHERE parent = 'users';

CREATE TABLE users_rebuilt (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL CHECK (kind IN ('local', 'social', 'service')),
	username TEXT UNIQUE,                 -- 三种合在一起唯一；人可以没有（NULL）
	password_hash TEXT NOT NULL,          -- 服务账号的占位；人的都是空串（口令在 idp_local_passwords）
	display_name TEXT,
	email TEXT,                           -- 名单上的邮箱，一律小写；NULL = 没有
	email_verified INTEGER NOT NULL DEFAULT 0 CHECK (email_verified IN (0, 1)), -- 本地账号的能不能拿它登录
	upstream TEXT,                        -- 第三方账号经哪个上游登录（配置里的上游名），显示时跟在名字后面
	upstream_email TEXT,                  -- 上游最近一次给的邮箱，照它给的写法；⛔ 不拿它认人
	upstream_email_verified INTEGER NOT NULL DEFAULT 0 CHECK (upstream_email_verified IN (0, 1)), -- 上游说它验证过没有
	avatar_url TEXT,
	internal_id TEXT UNIQUE,              -- 第三方账号由上游身份算出的稳定键：⛔ 不进日志、不出接口；以前建的账号没有
	role INTEGER DEFAULT 0,
	status INTEGER NOT NULL DEFAULT 1 CHECK (status IN (0, 1)),
	registered_at TEXT,                   -- 什么时候注册的；NULL = 还没注册（服务账号没有这回事，也是 NULL）
	added_by_id INTEGER,                  -- 谁加进名单的；那个账号之后可以被删，所以名字另存一份
	added_by TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	last_login_at TEXT,
	last_login_ip TEXT,
	CHECK (kind = 'social' OR internal_id IS NULL),
	CHECK (kind = 'social' OR username IS NOT NULL OR (kind = 'local' AND email IS NOT NULL))
);

-- 同一个邮箱有几个账号时只留一个有邮箱：外部账号先于本地的（它每次登录都要核对邮箱），启用的先于停用的，
-- 再按最近登录过的（没登录过的在后），再按先建的；⛔ 不合并、不删人
INSERT INTO users_rebuilt (id, kind, username, password_hash, display_name, email, email_verified, upstream, upstream_email, upstream_email_verified,
	avatar_url, internal_id, role, status, registered_at, created_at, updated_at, last_login_at, last_login_ip)
SELECT u.id, u.kind, u.username, u.password_hash, u.display_name,
	CASE u.kind WHEN 'service' THEN u.email ELSE k.address END,
	CASE WHEN u.kind = 'service' OR k.address IS NOT NULL THEN u.email_verified ELSE 0 END,
	u.upstream,
	CASE u.kind WHEN 'social' THEN NULLIF(u.email, '') END, u.upstream_email_verified,
	u.avatar_url, u.internal_id, u.role,
	CASE u.status WHEN 1 THEN 1 ELSE 0 END,
	-- 没设过口令的本地账号还登不进来，算还没注册
	CASE WHEN u.kind = 'social' OR (u.kind = 'local' AND EXISTS (SELECT 1 FROM idp_local_passwords p WHERE p.user_id = CAST(u.id AS TEXT) AND p.password_hash <> ''))
		THEN u.created_at END,
	u.created_at, u.updated_at, u.last_login_at, u.last_login_ip
FROM users u
LEFT JOIN (
	SELECT id, address, ROW_NUMBER() OVER (PARTITION BY address ORDER BY kind = 'social' DESC, status = 1 DESC, last_login_at DESC, created_at, id) AS place
	FROM (SELECT id, kind, status, last_login_at, created_at, NULLIF(lower(trim(email)), '') AS address FROM users WHERE kind IN ('local', 'social'))
	WHERE address IS NOT NULL
) k ON k.id = u.id AND k.place = 1;

-- 发到过的最大编号一起搬（同第 109 版）；要在下面加新的行之前
DELETE FROM sqlite_sequence WHERE name = 'users_rebuilt';
INSERT INTO sqlite_sequence (name, seq) SELECT 'users_rebuilt', seq FROM sqlite_sequence WHERE name = 'users';

INSERT INTO users_rebuilt (kind, password_hash, email, role, status, added_by_id, added_by, created_at, updated_at)
SELECT 'local', '', lower(trim(p.email)), p.role, 1, p.added_by_id, p.added_by, p.created_at, p.created_at
FROM preapproved_emails p
WHERE NOT EXISTS (SELECT 1 FROM users_rebuilt r WHERE r.kind IN ('local', 'social') AND r.email = lower(trim(p.email)))
ORDER BY p.created_at, p.email;
DROP TABLE preapproved_emails;

DROP TABLE users;
ALTER TABLE users_rebuilt RENAME TO users;
CREATE UNIQUE INDEX users_member_email ON users (email) WHERE kind IN ('local', 'social') AND email IS NOT NULL;

UPDATE members_rebuild SET after = (SELECT COUNT(*) FROM users WHERE added_by_id IS NULL) WHERE what = 'users';
UPDATE members_rebuild SET after = (SELECT COUNT(*) FROM user_identities) WHERE what = 'user_identities';
UPDATE members_rebuild SET after = (SELECT COUNT(*) FROM api_tokens) WHERE what = 'api_tokens';
UPDATE members_rebuild SET after = (SELECT COUNT(*) FROM auth_sessions) WHERE what = 'auth_sessions';
UPDATE members_rebuild SET after = (SELECT COUNT(*) FROM auth_refresh_tokens) WHERE what = 'auth_refresh_tokens';
UPDATE members_rebuild SET after = (SELECT COUNT(*) FROM pragma_foreign_key_check WHERE parent = 'users') WHERE what = 'orphans';
DROP TABLE members_rebuild;

-- +goose Down
-- 还没注册的回到预先批准的名单，没有账号名的本地账号用编号当账号名（旧表不许空）。同样要在不检查外键的连接上执行
CREATE TEMP TABLE members_rebuild (what TEXT PRIMARY KEY, before INTEGER NOT NULL, after INTEGER, CHECK (after IS NULL OR after = before));
INSERT INTO members_rebuild (what, before, after) SELECT 'foreign_keys', 0, foreign_keys FROM pragma_foreign_keys;
DROP TABLE members_rebuild;
CREATE TABLE preapproved_emails (
	email       TEXT PRIMARY KEY,
	role        INTEGER NOT NULL CHECK (role BETWEEN 1 AND 3),
	added_by_id INTEGER NOT NULL,
	added_by    TEXT NOT NULL,
	created_at  TEXT NOT NULL
);
INSERT INTO preapproved_emails (email, role, added_by_id, added_by, created_at)
SELECT email, role, COALESCE(added_by_id, 0), COALESCE(added_by, ''), created_at FROM users
WHERE kind = 'local' AND registered_at IS NULL AND username IS NULL AND status = 1 AND role BETWEEN 1 AND 3;
DELETE FROM users WHERE kind = 'local' AND registered_at IS NULL AND username IS NULL;
CREATE TABLE users_rebuilt (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL CHECK (kind IN ('local', 'social', 'service')),
	username TEXT UNIQUE,
	password_hash TEXT NOT NULL,
	display_name TEXT,
	email TEXT,
	upstream TEXT,
	upstream_email_verified INTEGER NOT NULL DEFAULT 0 CHECK (upstream_email_verified IN (0, 1)),
	avatar_url TEXT,
	internal_id TEXT UNIQUE,
	role INTEGER DEFAULT 0,
	status INTEGER DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	last_login_at TEXT,
	last_login_ip TEXT,
	email_verified INTEGER NOT NULL DEFAULT 0 CHECK (email_verified IN (0, 1)),
	last_attempt_at TEXT,
	CHECK (kind = 'social' OR (username IS NOT NULL AND internal_id IS NULL))
);
INSERT INTO users_rebuilt (id, kind, username, password_hash, display_name, email, upstream, upstream_email_verified, avatar_url, internal_id, role, status,
	created_at, updated_at, last_login_at, last_login_ip, email_verified)
SELECT id, kind, CASE kind WHEN 'social' THEN username ELSE COALESCE(username, 'user-' || id) END, password_hash, display_name,
	CASE kind WHEN 'social' THEN COALESCE(upstream_email, email) ELSE email END, upstream, upstream_email_verified, avatar_url, internal_id, role, status,
	created_at, updated_at, last_login_at, last_login_ip, email_verified
FROM users;
DELETE FROM sqlite_sequence WHERE name = 'users_rebuilt';
INSERT INTO sqlite_sequence (name, seq) SELECT 'users_rebuilt', seq FROM sqlite_sequence WHERE name = 'users';
DROP TABLE users;
ALTER TABLE users_rebuilt RENAME TO users;
CREATE UNIQUE INDEX users_local_verified_email ON users (email) WHERE kind = 'local' AND email_verified = 1;
