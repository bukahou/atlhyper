-- 入口路径上的共用组件：每个集群一张清单（集群设置里声明），每项是一个工作负载；
-- 声明了就表示这个集群所有从外面进来的入口都经过它（网关之前的那一段，K8s 对象关系推不出来）

-- +goose Up
CREATE TABLE IF NOT EXISTS cluster_entry_components (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    cluster_id  TEXT NOT NULL,
    namespace   TEXT NOT NULL,
    kind        TEXT NOT NULL,
    name        TEXT NOT NULL,
    note        TEXT NOT NULL DEFAULT '',
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    UNIQUE (cluster_id, namespace, kind, name)
);

-- +goose Down
DROP TABLE IF EXISTS cluster_entry_components;
