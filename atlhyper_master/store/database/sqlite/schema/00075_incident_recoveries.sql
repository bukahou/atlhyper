-- 事件进入恢复观察时按当时的快照记下的服务恢复时刻（主体的 Pod 都就绪、最后一个就绪的时刻）：
-- 事件页头的「服务恢复」优先读它；之后主体的 Pod 被换掉（新 Pod 的就绪在异常结束之后）也不再变成「未知」。
-- 复发时删掉（新一段另记）。改版前的事件没有这一行，照旧按现在的快照取。随事件一起删
-- +goose Up
CREATE TABLE aiops_incident_recoveries (
	incident_id TEXT PRIMARY KEY,
	at          TEXT NOT NULL,
	basis       TEXT NOT NULL,
	FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE IF EXISTS aiops_incident_recoveries;
