-- 给成员寄的信（验证码、邮箱被改了的通知）寄成没有：每寄一封一行，每小时的上限也按它数。⛔ 不记寄给谁、码是什么

-- +goose Up
CREATE TABLE account_mails (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	kind       TEXT NOT NULL,
	status     TEXT NOT NULL CHECK (status IN ('sending', 'success', 'failed')),
	error_kind TEXT NOT NULL DEFAULT '',
	sent_at    TEXT NOT NULL,
	CHECK (status = 'failed' OR error_kind = '')
);
CREATE INDEX account_mails_kind ON account_mails (kind, sent_at);

-- 名单上的邮箱都能拿来登录：有名单之前建的本地账号，邮箱没有标上，只认账号名
UPDATE users SET email_verified = 1 WHERE kind = 'local' AND email IS NOT NULL AND email_verified = 0;

-- +goose Down
-- 标上能登录的不改回去：旧版本照样认它
DROP TABLE account_mails;
