-- 事件处理人的版本：认领、转交、接手、放手各让它前进一次（放手也算），页面提交它看到的版本，
-- 版本已变（别人刚改过处理人）时按冲突拒绝。放手会删掉 incident_owners 那一行，版本要比那一行活得久，所以单独一张表。
-- 改版前的事件没有这一行，读出来版本为 0；页面带着 0 提交照常改，改后从 1 开始。

-- +goose Up
CREATE TABLE incident_owner_versions (
	incident_id TEXT PRIMARY KEY,
	version     INTEGER NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS incident_owner_versions;
