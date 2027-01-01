-- 事件的证据里「比平时差」的那几个数（现在、前几天同一时刻、变差之前、从什么时候起），JSON（aiops.WorseThanUsual）；
-- 别的信号与以前的记录为空串。页面按这几个数用各种语言写，不从中文原文里读

-- +goose Up
ALTER TABLE aiops_incident_signals ADD COLUMN usual TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE aiops_incident_signals DROP COLUMN usual;
