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

-- +goose Down
DROP TABLE account_mails;
