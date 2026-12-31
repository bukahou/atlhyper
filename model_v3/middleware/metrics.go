package middleware

// 收哪几个指标：采集器只留这些，Station 按这些名字查。加一个要两边都用得上才加——TiDB 一家自己公布的一次就有十几万行
const (
	MetricUp        = "up" // 抓取自带的：1 = 抓到了，0 = 连不上
	MetricMemory    = "process_resident_memory_bytes"
	MetricStartedAt = "process_start_time_seconds"

	MetricTiDBConnections = "tidb_server_connections"
	MetricTiDBQueries     = "tidb_server_query_total"                   // 按 result 分：OK、Error
	MetricTiDBErrors      = "tidb_server_execute_error_total"           // 按 type 的前半段分：planner、kv、schema
	MetricTiDBDuration    = "tidb_server_handle_query_duration_seconds" // 只有次数与合计，没有分布的各档
	MetricPDCluster       = "pd_cluster_status"                         // 只有当主的 PD 有
	MetricPDRegions       = "pd_regions_status"                         // 不当主的也有，都是 0
	MetricTiKVStore       = "tikv_store_size_bytes"

	// Redis 的照官方 redis 接收器的叫法
	MetricRedisUptime      = "redis.uptime"
	MetricRedisConnections = "redis.clients.connected"
	MetricRedisRejected    = "redis.connections.rejected"
	MetricRedisMemory      = "redis.memory.used"
	MetricRedisMaxMemory   = "redis.maxmemory"
	MetricRedisCommands    = "redis.commands.processed"
	MetricRedisHits        = "redis.keyspace.hits"
	MetricRedisMisses      = "redis.keyspace.misses"
	MetricRedisEvicted     = "redis.keys.evicted"

	// PostgreSQL 的照官方 postgresql 接收器的叫法，都是一个库一条
	MetricPostgresBackends   = "postgresql.backends"
	MetricPostgresCommits    = "postgresql.commits"
	MetricPostgresRollbacks  = "postgresql.rollbacks"
	MetricPostgresSize       = "postgresql.db_size"
	MetricPostgresBlocksHit  = "postgresql.blks_hit"
	MetricPostgresBlocksRead = "postgresql.blks_read"
	MetricPostgresDeadlocks  = "postgresql.deadlocks"

	// MySQL 的照官方 mysql 接收器的叫法
	MetricMySQLThreads     = "mysql.threads" // 按 kind 分：connected、running、cached、created
	MetricMySQLQueries     = "mysql.query.count"
	MetricMySQLSlow        = "mysql.query.slow.count"
	MetricMySQLBufferUsed  = "mysql.buffer_pool.usage" // 按 status 分：clean、dirty
	MetricMySQLBufferLimit = "mysql.buffer_pool.limit"
	MetricMySQLUptime      = "mysql.uptime"
)

// ThreadsConnected MySQL 现在接着几个连接的那一条
const ThreadsConnected = "connected"

// 一个分布在查询里分成的两条
const (
	DurationCount = MetricTiDBDuration + "_count"
	DurationSum   = MetricTiDBDuration + "_sum"
)

// 按 type 分成几条的，留哪几条
const (
	PDCapacity           = "storage_capacity"
	PDUsed               = "storage_size"
	PDStoresUp           = "store_up_count"
	PDStoresDown         = "store_down_count"
	PDStoresDisconnected = "store_disconnected_count"
	PDStoresUnhealthy    = "store_unhealth_count" // PD 自己就是这么写的
	PDStoresLowSpace     = "store_low_space_count"
	PDRegionsMissingPeer = "miss-peer-region-count"
	PDRegionsDownPeer    = "down-peer-region-count"
	TiKVCapacity         = "capacity"
	TiKVAvailable        = "available"
	TiKVUsed             = "used"
)

// ResultError 语句没有执行成的那一条
const ResultError = "Error"
