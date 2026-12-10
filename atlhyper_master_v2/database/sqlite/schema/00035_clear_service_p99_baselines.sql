-- 服务的 P99 基线改为只学请求够数的窗口（aiops.MinServiceRequests）。此前每轮都学，低流量服务的窗口里常常只有
-- 几个极快的健康检查，平时的范围被压到远低于真实请求；清掉已有的这一项，按新规则从头学（还在学时不画带、
-- 方案成功条件不加 P99）。同一服务的其他指标、别的实体不动

-- +goose Up
DELETE FROM aiops_baseline_states WHERE metric_name = 'apm_p99_latency';

-- +goose Down
-- 清掉的是学出来的状态，不提供回退（回退后从头学即可）。
