-- 每个服务在页面上是第几种颜色：第一次见到时取空着的号，之后不变。app 是应用，service 是去掉环境结尾的服务名
-- （正式与开发里的同一个服务是一行）；color 1–7，0 = 用完了、灰的

-- +goose Up
CREATE TABLE service_colors (
	cluster_id TEXT NOT NULL,
	app        TEXT NOT NULL,
	service    TEXT NOT NULL,
	color      INTEGER NOT NULL CHECK (color BETWEEN 0 AND 7),
	last_seen  TEXT NOT NULL,
	PRIMARY KEY (cluster_id, app, service)
);

-- +goose Down
DROP TABLE service_colors;
