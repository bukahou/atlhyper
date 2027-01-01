-- 网页登录的会话：短期的访问令牌（JWT，带会话编号）+ 可轮换的刷新令牌（放在 HttpOnly Cookie 里）。
-- 一次登录一行会话；每次刷新换一枚新的刷新令牌，同一次登录的令牌按 session_id 串成一条链（parent_hash 指向换掉的那一枚）。
-- 刷新令牌只存 SHA-256，不存原文。删除用户时会话与令牌随外键一起删除（连接开了 foreign_keys）。
-- 时间列与其他表一样存 UTC 的 RFC 3339（秒精度，Z 结尾）。

-- +goose Up
CREATE TABLE auth_sessions (
	id              TEXT PRIMARY KEY,
	user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	method          TEXT NOT NULL CHECK (method IN ('password', 'oidc')),
	created_at      TEXT NOT NULL,
	last_used_at    TEXT NOT NULL,
	idle_expires_at TEXT NOT NULL,
	expires_at      TEXT NOT NULL,
	revoked_at      TEXT,
	revoke_reason   TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_auth_sessions_user ON auth_sessions(user_id);

CREATE TABLE auth_refresh_tokens (
	token_hash  TEXT PRIMARY KEY,
	session_id  TEXT NOT NULL REFERENCES auth_sessions(id) ON DELETE CASCADE,
	parent_hash TEXT NOT NULL DEFAULT '',
	issued_at   TEXT NOT NULL,
	used_at     TEXT
);

CREATE INDEX idx_auth_refresh_tokens_session ON auth_refresh_tokens(session_id);

-- +goose Down
DROP INDEX IF EXISTS idx_auth_refresh_tokens_session;
DROP TABLE IF EXISTS auth_refresh_tokens;
DROP INDEX IF EXISTS idx_auth_sessions_user;
DROP TABLE IF EXISTS auth_sessions;
