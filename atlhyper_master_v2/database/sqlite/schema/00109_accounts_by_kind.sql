-- 账号分成三种：本地（local，口令登录）、第三方（social，经外部身份登录）、服务账号（service）。种类没有默认值：建号的语句漏写它就建不出来。
-- 原来的 human 按有没有外部身份分进前两种；第三方账号可以没有用户名，已有的照旧留着。
--
-- 改 users 的约束只能重建整张表，而 api_tokens、auth_sessions 随 users 级联删除：这一份要在不检查外键的连接上执行
-- （migrations.go 的 foreignKeysOffVersions），开头核对一次，检查着外键就不往下走。整份在 goose 的一个事务里，版本号随它一起提交。

-- +goose Up
CREATE TEMP TABLE accounts_rebuild (
	what   TEXT PRIMARY KEY,
	before INTEGER NOT NULL,
	after  INTEGER,
	CHECK (after IS NULL OR after = before)
);
-- 检查着外键时停在这里：0 = 没在检查
INSERT INTO accounts_rebuild (what, before, after) SELECT 'foreign_keys', 0, foreign_keys FROM pragma_foreign_keys;
INSERT INTO accounts_rebuild (what, before) SELECT 'users', COUNT(*) FROM users;
INSERT INTO accounts_rebuild (what, before) SELECT 'api_tokens', COUNT(*) FROM api_tokens;
INSERT INTO accounts_rebuild (what, before) SELECT 'auth_sessions', COUNT(*) FROM auth_sessions;
INSERT INTO accounts_rebuild (what, before) SELECT 'auth_refresh_tokens', COUNT(*) FROM auth_refresh_tokens;
-- 指向不存在的用户的行：手工改过库的会留下几行，不因此挡住升级，只要重建没有多出来
INSERT INTO accounts_rebuild (what, before) SELECT 'orphans', COUNT(*) FROM pragma_foreign_key_check WHERE parent = 'users';

CREATE TABLE users_rebuilt (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL CHECK (kind IN ('local', 'social', 'service')),
	username TEXT UNIQUE,                 -- 三种合在一起唯一；第三方账号可以没有（NULL）
	password_hash TEXT NOT NULL,
	display_name TEXT,
	email TEXT,
	upstream TEXT,                        -- 第三方账号经哪个上游登录（配置里的上游名），显示时跟在名字后面
	upstream_email_verified INTEGER NOT NULL DEFAULT 0 CHECK (upstream_email_verified IN (0, 1)), -- 上游说邮箱验证过没有；不是向本系统证明过的
	avatar_url TEXT,
	internal_id TEXT UNIQUE,              -- 第三方账号由上游身份算出的稳定键：⛔ 不进日志、不出接口；以前建的账号没有
	role INTEGER DEFAULT 0,
	status INTEGER DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	last_login_at TEXT,
	last_login_ip TEXT,
	CHECK (kind = 'social' OR (username IS NOT NULL AND internal_id IS NULL))
);

INSERT INTO users_rebuilt (id, kind, username, password_hash, display_name, email, upstream, role, status, created_at, updated_at, last_login_at, last_login_ip)
SELECT u.id,
	CASE WHEN u.kind = 'service' THEN 'service' WHEN i.issuer IS NULL THEN 'local' ELSE 'social' END,
	u.username, u.password_hash, u.display_name, u.email,
	-- 以前没记上游名：先用签发方的主机名，下次登录时换成配置里的
	CASE WHEN u.kind = 'service' OR i.issuer IS NULL THEN NULL
		ELSE substr(i.address, 1, instr(i.address || '/', '/') - 1) END,
	u.role, u.status, u.created_at, u.updated_at, u.last_login_at, u.last_login_ip
FROM users u
LEFT JOIN (
	SELECT user_id, issuer, CASE WHEN instr(issuer, '://') > 0 THEN substr(issuer, instr(issuer, '://') + 3) ELSE issuer END AS address
	FROM user_identities WHERE id IN (SELECT MIN(id) FROM user_identities GROUP BY user_id)
) i ON i.user_id = u.id;

-- 发到过的最大编号一起搬：不搬的话，删掉的最大编号会发给下一个新人，而审计、对话、处理人按编号记着旧人
DELETE FROM sqlite_sequence WHERE name = 'users_rebuilt';
INSERT INTO sqlite_sequence (name, seq) SELECT 'users_rebuilt', seq FROM sqlite_sequence WHERE name = 'users';

DROP TABLE users;
ALTER TABLE users_rebuilt RENAME TO users;

-- 上游给的邮箱（审计用）
ALTER TABLE user_identities ADD COLUMN email TEXT;

-- 这次登录是什么时候认证的、经哪个上游（账号密码登录的为空）；升级前的登录两样都不知道
ALTER TABLE auth_sessions ADD COLUMN authenticated_at TEXT;
ALTER TABLE auth_sessions ADD COLUMN upstream TEXT;

UPDATE accounts_rebuild SET after = (SELECT COUNT(*) FROM users) WHERE what = 'users';
UPDATE accounts_rebuild SET after = (SELECT COUNT(*) FROM api_tokens) WHERE what = 'api_tokens';
UPDATE accounts_rebuild SET after = (SELECT COUNT(*) FROM auth_sessions) WHERE what = 'auth_sessions';
UPDATE accounts_rebuild SET after = (SELECT COUNT(*) FROM auth_refresh_tokens) WHERE what = 'auth_refresh_tokens';
UPDATE accounts_rebuild SET after = (SELECT COUNT(*) FROM pragma_foreign_key_check WHERE parent = 'users') WHERE what = 'orphans';
DROP TABLE accounts_rebuild;

-- +goose Down
-- 回到只分人与服务账号的第 108 版：没有用户名的第三方账号用编号当用户名（旧表不许空）。同样要在不检查外键的连接上执行
CREATE TEMP TABLE accounts_rebuild (what TEXT PRIMARY KEY, before INTEGER NOT NULL, after INTEGER, CHECK (after IS NULL OR after = before));
INSERT INTO accounts_rebuild (what, before, after) SELECT 'foreign_keys', 0, foreign_keys FROM pragma_foreign_keys;
DROP TABLE accounts_rebuild;
ALTER TABLE auth_sessions DROP COLUMN upstream;
ALTER TABLE auth_sessions DROP COLUMN authenticated_at;
ALTER TABLE user_identities DROP COLUMN email;
CREATE TABLE users_rebuilt (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT UNIQUE NOT NULL,
	password_hash TEXT NOT NULL,
	display_name TEXT,
	email TEXT,
	role INTEGER DEFAULT 0,
	status INTEGER DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	last_login_at TEXT,
	last_login_ip TEXT,
	kind TEXT NOT NULL DEFAULT 'human' CHECK (kind IN ('human', 'service'))
);
INSERT INTO users_rebuilt (id, username, password_hash, display_name, email, role, status, created_at, updated_at, last_login_at, last_login_ip, kind)
SELECT id, COALESCE(username, 'user-' || id), password_hash, display_name, email, role, status, created_at, updated_at, last_login_at, last_login_ip,
	CASE kind WHEN 'service' THEN 'service' ELSE 'human' END
FROM users;
DELETE FROM sqlite_sequence WHERE name = 'users_rebuilt';
INSERT INTO sqlite_sequence (name, seq) SELECT 'users_rebuilt', seq FROM sqlite_sequence WHERE name = 'users';
DROP TABLE users;
ALTER TABLE users_rebuilt RENAME TO users;
