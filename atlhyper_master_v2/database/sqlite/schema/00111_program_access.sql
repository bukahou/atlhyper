-- 外部程序（Claude 这类 MCP 客户端）的连接放进身份内核自己的表（github.com/bukahou/akasha/pkg/idp/store/sqlstore）：
-- 等人点允许的请求、授权码、令牌（只存哈希）、允许的记录。只建表，不动已有的数据。

-- +goose Up
-- 内核第 1 步的建表语句，逐字照抄（kernel_schema_test.go 与内核给的比对）。⛔ 不在这里改；内核以后加新的一步，另写一份迁移
-- kernel:begin
CREATE TABLE IF NOT EXISTS idp_schema_versions (
  component TEXT    NOT NULL,
  version   INTEGER NOT NULL,
  PRIMARY KEY (component, version)
);
CREATE TABLE idp_mcp_requests (
  id          INTEGER PRIMARY KEY,
  handle_hash TEXT    NOT NULL UNIQUE,                   -- 句柄的 SHA-256; 不存明文
  request     TEXT    NOT NULL CHECK (length(CAST(request AS BLOB)) <= 4096),
  expires_at  INTEGER NOT NULL                           -- Unix 秒 (下同)
);
CREATE INDEX idp_mcp_requests_expires ON idp_mcp_requests (expires_at);
CREATE TABLE idp_mcp_auth_codes (
  id             INTEGER PRIMARY KEY,
  code_hash      TEXT    NOT NULL UNIQUE,
  client_id      TEXT    NOT NULL CHECK (length(CAST(client_id AS BLOB)) <= 512),
  user_id        TEXT    NOT NULL CHECK (length(CAST(user_id AS BLOB)) BETWEEN 1 AND 128),
  redirect_uri   TEXT    NOT NULL CHECK (length(CAST(redirect_uri AS BLOB)) <= 2048),
  scope          TEXT    NOT NULL CHECK (length(CAST(scope AS BLOB)) <= 255),
  nonce          TEXT    NOT NULL DEFAULT '' CHECK (length(CAST(nonce AS BLOB)) <= 255),
  pkce_challenge TEXT    NOT NULL CHECK (length(CAST(pkce_challenge AS BLOB)) <= 128),
  expires_at     INTEGER NOT NULL,
  consumed       INTEGER NOT NULL DEFAULT 0 CHECK (consumed IN (0, 1)),
  auth_time      INTEGER,
  resource       TEXT    NOT NULL DEFAULT '' CHECK (length(CAST(resource AS BLOB)) <= 512)
);
CREATE INDEX idp_mcp_auth_codes_grant ON idp_mcp_auth_codes (user_id, client_id);
CREATE INDEX idp_mcp_auth_codes_client ON idp_mcp_auth_codes (client_id);
CREATE INDEX idp_mcp_auth_codes_expires ON idp_mcp_auth_codes (expires_at);
CREATE TABLE idp_mcp_refresh_tokens (
  id                INTEGER PRIMARY KEY,
  token_hash        TEXT    NOT NULL UNIQUE,
  family_id         TEXT    NOT NULL DEFAULT '',         -- 这一次连接 = 原始授权码的 code_hash
  user_id           TEXT    NOT NULL CHECK (length(CAST(user_id AS BLOB)) BETWEEN 1 AND 128),
  client_id         TEXT    NOT NULL CHECK (length(CAST(client_id AS BLOB)) <= 512),
  scope             TEXT    NOT NULL CHECK (length(CAST(scope AS BLOB)) <= 255),
  expires_at        INTEGER NOT NULL,
  revoked           INTEGER NOT NULL DEFAULT 0 CHECK (revoked IN (0, 1)),
  replaced_at       INTEGER,                             -- 续期把它换掉的时刻
  auth_time         INTEGER,
  family_started_at INTEGER,
  resource          TEXT    NOT NULL DEFAULT '' CHECK (length(CAST(resource AS BLOB)) <= 512),
  access_hash       TEXT    UNIQUE,                      -- 一起签出的访问令牌的 SHA-256
  access_scope      TEXT    CHECK (length(CAST(access_scope AS BLOB)) <= 255),
  access_issued_at  INTEGER,
  access_expires_at INTEGER                              -- 0 = 作废了
);
CREATE INDEX idp_mcp_refresh_tokens_family ON idp_mcp_refresh_tokens (family_id);
CREATE INDEX idp_mcp_refresh_tokens_grant ON idp_mcp_refresh_tokens (user_id, client_id, resource, access_issued_at);
CREATE INDEX idp_mcp_refresh_tokens_client ON idp_mcp_refresh_tokens (client_id);
CREATE INDEX idp_mcp_refresh_tokens_purge ON idp_mcp_refresh_tokens (family_started_at, expires_at);
CREATE TABLE idp_mcp_consents (
  id           INTEGER PRIMARY KEY,
  user_id      TEXT    NOT NULL CHECK (length(CAST(user_id AS BLOB)) BETWEEN 1 AND 128),
  client_id    TEXT    NOT NULL CHECK (length(CAST(client_id AS BLOB)) <= 512),
  resource     TEXT    NOT NULL DEFAULT '' CHECK (length(CAST(resource AS BLOB)) <= 512),
  scope        TEXT    NOT NULL DEFAULT '' CHECK (length(CAST(scope AS BLOB)) <= 255),
  created_at   INTEGER NOT NULL,
  revoked_at   INTEGER,
  claimed_name TEXT    NOT NULL DEFAULT '' CHECK (length(claimed_name) <= 100) -- 程序自称的, 没人核实过
);
CREATE INDEX idp_mcp_consents_grant ON idp_mcp_consents (user_id, client_id, resource);
INSERT INTO idp_schema_versions (component, version) VALUES ('mcpaccess', 1);
-- kernel:end

-- +goose Down
DROP TABLE idp_mcp_consents;
DROP TABLE idp_mcp_refresh_tokens;
DROP TABLE idp_mcp_auth_codes;
DROP TABLE idp_mcp_requests;
DELETE FROM idp_schema_versions WHERE component = 'mcpaccess';
