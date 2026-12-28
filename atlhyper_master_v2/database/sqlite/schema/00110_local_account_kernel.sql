-- 本地账号的口令、登录失败的计数、设定码、流程与吊销时刻放进身份内核自己的表（github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore），
-- 已有的口令搬过去，本地账号的 users.password_hash 清空：留着的话，换过口令之后那里还是旧的一份。
-- 第三方账号本来就没有口令；服务账号的占位照旧。

-- +goose Up
-- 内核第 1 步的建表语句，逐字照抄（kernel_schema_test.go 与内核给的比对）。⛔ 不在这里改；内核以后加新的一步，另写一份迁移
-- kernel:begin
CREATE TABLE IF NOT EXISTS idp_schema_versions (
  component TEXT    NOT NULL,
  version   INTEGER NOT NULL,
  PRIMARY KEY (component, version)
);
CREATE TABLE idp_local_passwords (
  user_id       TEXT    PRIMARY KEY CHECK (length(CAST(user_id AS BLOB)) BETWEEN 1 AND 128),
  password_hash TEXT    NOT NULL CHECK (length(CAST(password_hash AS BLOB)) <= 255),
  must_change   INTEGER NOT NULL DEFAULT 0 CHECK (must_change IN (0, 1)),
  changed_at    INTEGER
);
CREATE TABLE idp_local_flows (
  flow_key   TEXT    PRIMARY KEY CHECK (length(CAST(flow_key AS BLOB)) BETWEEN 1 AND 128),
  value      BLOB    NOT NULL,
  nonce      TEXT    NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE INDEX idp_local_flows_expires ON idp_local_flows (expires_at);
CREATE TABLE idp_local_counters (
  dimension     TEXT    NOT NULL CHECK (length(CAST(dimension AS BLOB)) BETWEEN 1 AND 32),
  counter_key   TEXT    NOT NULL CHECK (length(CAST(counter_key AS BLOB)) <= 255),
  fail_count    INTEGER NOT NULL,
  first_fail_at INTEGER NOT NULL,
  decay_from    INTEGER NOT NULL,
  PRIMARY KEY (dimension, counter_key)
);
CREATE INDEX idp_local_counters_decay ON idp_local_counters (decay_from);
CREATE TABLE idp_local_codes (
  purpose     TEXT    NOT NULL CHECK (length(CAST(purpose AS BLOB)) BETWEEN 1 AND 64),
  subject     TEXT    NOT NULL CHECK (length(CAST(subject AS BLOB)) <= 255),
  id          TEXT    NOT NULL UNIQUE,
  code_hash   BLOB    NOT NULL,
  payload     TEXT    NOT NULL DEFAULT '' CHECK (length(CAST(payload AS BLOB)) <= 1024),
  attempts    INTEGER NOT NULL DEFAULT 0,
  expires_at  INTEGER NOT NULL,
  consumed_at INTEGER,
  PRIMARY KEY (purpose, subject)
);
CREATE INDEX idp_local_codes_subject ON idp_local_codes (subject);
CREATE INDEX idp_local_codes_expires ON idp_local_codes (expires_at);
CREATE TABLE idp_local_sessions (
  id                 TEXT    PRIMARY KEY,
  user_id            TEXT    NOT NULL CHECK (length(CAST(user_id AS BLOB)) BETWEEN 1 AND 128),
  refresh_hash       BLOB    NOT NULL UNIQUE,
  prev_hash          BLOB,
  family_hash        BLOB    UNIQUE,
  created_at         INTEGER NOT NULL,
  last_active_at     INTEGER NOT NULL,
  expires_at         INTEGER NOT NULL,
  rotated_at         INTEGER,
  device_description TEXT    NOT NULL DEFAULT '' CHECK (length(CAST(device_description AS BLOB)) <= 1024),
  device_source      TEXT    NOT NULL DEFAULT '' CHECK (length(CAST(device_source AS BLOB)) <= 255),
  methods            TEXT    NOT NULL DEFAULT '' CHECK (length(CAST(methods AS BLOB)) <= 255),
  assurance_level    INTEGER NOT NULL DEFAULT 0,
  authenticated_at   INTEGER,
  revoked            INTEGER NOT NULL DEFAULT 0 CHECK (revoked IN (0, 1))
);
CREATE INDEX idp_local_sessions_user ON idp_local_sessions (user_id);
CREATE INDEX idp_local_sessions_prev ON idp_local_sessions (prev_hash);
CREATE INDEX idp_local_sessions_expires ON idp_local_sessions (expires_at);
CREATE TABLE idp_local_epochs (
  epoch_key TEXT    PRIMARY KEY CHECK (length(CAST(epoch_key AS BLOB)) <= 128),
  epoch     INTEGER NOT NULL
);
CREATE INDEX idp_local_epochs_epoch ON idp_local_epochs (epoch);
INSERT INTO idp_schema_versions (component, version) VALUES ('localaccount', 1);
-- kernel:end

-- 哈希原样搬：bcrypt 照样认，登录一次换成现在的算法。什么时候设的不知道（NULL）。放不进新表的（>255 字节，本来就登不进）不搬
INSERT INTO idp_local_passwords (user_id, password_hash)
SELECT CAST(id AS TEXT), password_hash FROM users
WHERE kind = 'local' AND password_hash <> '' AND length(CAST(password_hash AS BLOB)) <= 255;
UPDATE users SET password_hash = '' WHERE kind = 'local';

-- 本地账号的邮箱是不是向本系统证明过（按邮箱找人只认证明过的）。现在没有验证邮箱的办法，都是 0；第三方账号的看 upstream_email_verified
ALTER TABLE users ADD COLUMN email_verified INTEGER NOT NULL DEFAULT 0 CHECK (email_verified IN (0, 1));
CREATE UNIQUE INDEX users_local_verified_email ON users (email) WHERE kind = 'local' AND email_verified = 1;

-- +goose Down
DROP INDEX users_local_verified_email;
ALTER TABLE users DROP COLUMN email_verified;
UPDATE users SET password_hash = COALESCE((SELECT p.password_hash FROM idp_local_passwords p WHERE p.user_id = CAST(users.id AS TEXT)), '') WHERE kind = 'local';
DROP TABLE idp_local_epochs;
DROP TABLE idp_local_sessions;
DROP TABLE idp_local_codes;
DROP TABLE idp_local_counters;
DROP TABLE idp_local_flows;
DROP TABLE idp_local_passwords;
DROP TABLE idp_schema_versions;
