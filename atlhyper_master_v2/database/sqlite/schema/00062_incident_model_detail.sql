-- 时间线与事件证据另存一份交给模型的原文（原因码按模型的写法：K8s 原因名原样，自己的码带说法）；
-- 之前的行为空串，读的一方退回给人的原文

-- +goose Up
ALTER TABLE aiops_incident_timeline ADD COLUMN model_detail TEXT NOT NULL DEFAULT '';
ALTER TABLE aiops_incident_signals ADD COLUMN model_detail TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE aiops_incident_signals DROP COLUMN model_detail;
ALTER TABLE aiops_incident_timeline DROP COLUMN model_detail;
