-- 不在 K8s 里的机器：每台一行，归在某个集群下面。令牌只存散列；吊销之后散列清空、行留着（名字可以再用）
-- machine_silences 每一次没有声音从什么时候到什么时候；几台同时没有声音的算一起，lead_id 是其中领头的那一台（单独一台时是它自己）

-- +goose Up
CREATE TABLE machines (
	id              TEXT PRIMARY KEY,
	cluster_id      TEXT NOT NULL,
	name            TEXT NOT NULL,
	token_hash      TEXT NOT NULL,
	token_issued_at TEXT NOT NULL,
	sometimes_off   INTEGER NOT NULL DEFAULT 0 CHECK (sometimes_off IN (0, 1)),
	created_by      TEXT NOT NULL,
	created_at      TEXT NOT NULL,
	last_seen_at    TEXT,
	revoked_at      TEXT,
	CHECK ((revoked_at IS NULL) = (token_hash != ''))
);
CREATE UNIQUE INDEX machines_name ON machines (cluster_id, name) WHERE revoked_at IS NULL;
CREATE UNIQUE INDEX machines_token ON machines (token_hash) WHERE revoked_at IS NULL;

CREATE TABLE machine_silences (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	machine_id TEXT NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
	lead_id    TEXT NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
	started_at TEXT NOT NULL,
	ended_at   TEXT
);
CREATE UNIQUE INDEX machine_silences_open ON machine_silences (machine_id) WHERE ended_at IS NULL;
CREATE INDEX machine_silences_machine ON machine_silences (machine_id, started_at);

-- +goose Down
DROP TABLE machine_silences;
DROP TABLE machines;
