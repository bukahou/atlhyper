package database

import (
	"context"
	"time"
)

// ErrorGroup 一种错误（错误合并 S4）：同一个服务、同一种错误类型、同一个出错的操作、调的是同一个对端
type ErrorGroup struct {
	ClusterID   string
	Fingerprint string
	Service     string
	Namespace   string
	ErrorType   string // 空串 = 没有异常事件
	Operation   string
	Peer        string // 出错的是调用别人的那一段时：调的是谁；收请求一侧为空串
	Class       string // 类别（apm.ErrorGroupKey.Class）：空串 = 服务端的
	FirstSeen   time.Time
	LastSeen    time.Time
	KnownBy     string    // 标为已知的人；没标为空串
	KnownAt     time.Time // 没标为零值
	// Scheme 最近一次按哪一版分法记下（apm.ErrorGroupScheme）；加这一列之前记的为 0
	Scheme int
	// StatusCode / Method 最近一次合入时这一种里最常见的 HTTP 状态码与出错那一段的方法；那一段没有时保留上一次的（0 / 空串 = 从没记到）
	StatusCode int
	Method     string
	// Environment 服务的环境（没报为空串）
	Environment string
	// LegacyFingerprint 去掉命名空间与环境的旧指纹（errorgroups.LegacyFingerprint）：同一种错误在几个命名空间 / 环境里分成的几种相同。
	// 分法加命名空间与环境之前记下的那一行为空串（它自己的指纹就是旧指纹）
	LegacyFingerprint string
	// SplitFrom 异常类型认同一段日志记录里的之后（第 5 版）从「异常类型为空」那一种分出来的：拆之前那一种的指纹；不是分出来的为空串
	SplitFrom string
	// InheritFrom 写入时用（不存库）：新建这一行时从这几个指纹的那一行继承第一次出现（取最早）与已知标记——
	// 旧指纹那一行、拆之前那一种与它的旧指纹那一行；空串不算
	InheritFrom []string
}

// ErrorGroupEpisode 一种错误出现的一回：一段连续出现的时间
type ErrorGroupEpisode struct {
	ClusterID   string
	Fingerprint string
	StartedAt   time.Time
	EndedAt     time.Time // 还没结束为零值
	Count       int64
	IncidentID  string // 开始时同一时间段的事件；没有为空串
}

// ErrorEpisodeSummary 一种错误的回合概况
type ErrorEpisodeSummary struct {
	Fingerprint      string
	Episodes         int
	LatestStartedAt  time.Time
	LatestIncidentID string
	LatestOpen       bool // 最近一回还没结束
}

// ErrorGroupRepository 错误合并的两张表
type ErrorGroupRepository interface {
	// UpsertGroup 合入一种错误这一段的情况：没有就建；有就把第一次取早、最近一次取晚，命名空间取这一次的。
	// 新建时，库里有指纹等于它的旧指纹的那一行（分法改之前记下的）就继承它的第一次出现（取早）与已知标记
	UpsertGroup(ctx context.Context, g *ErrorGroup) error
	// ListSuccessors 旧指纹是 legacyFingerprint 的几种（分法改之前的那一种现在分成的；按最近一次倒序，最多 limit 条）
	ListSuccessors(ctx context.Context, clusterID, legacyFingerprint string, limit int) ([]*ErrorGroup, error)
	// ListSplitFrom 从 splitFrom 那一种（异常类型为空）按日志里的异常类型分出来的几种（按最近一次倒序，最多 limit 条）
	ListSplitFrom(ctx context.Context, clusterID, splitFrom string, limit int) ([]*ErrorGroup, error)
	// ListGroups 一个集群的全部种类（按最近一次倒序，最多 limit 条）
	ListGroups(ctx context.Context, clusterID string, limit int) ([]*ErrorGroup, error)
	// GetGroup found = false 表示没有这一种
	GetGroup(ctx context.Context, clusterID, fingerprint string) (g *ErrorGroup, found bool, err error)
	// SetKnown 标为已知；返回改了没有（没有这一种时为 false）
	SetKnown(ctx context.Context, clusterID, fingerprint, by string, at time.Time) (bool, error)
	// RefreshedUntil 这个集群已经刷新到的时刻；found = false 表示还没刷过
	RefreshedUntil(ctx context.Context, clusterID string) (at time.Time, found bool, err error)
	// SetRefreshedUntil 记下已经刷新到的时刻
	SetRefreshedUntil(ctx context.Context, clusterID string, at time.Time) error

	// OpenEpisode 还没结束的那一回；found = false 表示没有
	OpenEpisode(ctx context.Context, clusterID, fingerprint string) (e *ErrorGroupEpisode, found bool, err error)
	InsertEpisode(ctx context.Context, e *ErrorGroupEpisode) error
	// AddToEpisode 这一回的次数加 n
	AddToEpisode(ctx context.Context, clusterID, fingerprint string, startedAt time.Time, n int64) error
	// FillEpisodeIncident 这一回的事件号还空着时补上（已有的不改）；返回补了没有
	FillEpisodeIncident(ctx context.Context, clusterID, fingerprint string, startedAt time.Time, incidentID string) (bool, error)
	// CloseQuietEpisodes 最近一次早于 quietSince 的种类：还没结束的那一回以最近一次为结束；返回结束了几回
	CloseQuietEpisodes(ctx context.Context, clusterID string, quietSince time.Time) (int64, error)
	// ListEpisodes 一种错误的各回（开始时间倒序，最多 limit 条）
	ListEpisodes(ctx context.Context, clusterID, fingerprint string, limit int) ([]*ErrorGroupEpisode, error)
	// EpisodeSummaries 一个集群里每一种错误的回合概况
	EpisodeSummaries(ctx context.Context, clusterID string) ([]*ErrorEpisodeSummary, error)
	// IncidentFingerprints 有哪几种错误的某一回（含已经结束的）记着这起事件的编号
	IncidentFingerprints(ctx context.Context, clusterID, incidentID string) ([]string, error)

	// DeleteBefore 删除最近一次早于 before 的种类（连同各回）与结束早于 before 的回合，返回删除的行数
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}

// ErrorGroupDialect SQL 方言
type ErrorGroupDialect interface {
	UpsertGroup(g *ErrorGroup) (string, []any)
	SelectGroups(clusterID string, limit int) (string, []any)
	SelectGroup(clusterID, fingerprint string) (string, []any)
	SelectSuccessors(clusterID, legacyFingerprint string, limit int) (string, []any)
	SelectSplitFrom(clusterID, splitFrom string, limit int) (string, []any)
	SetKnown(clusterID, fingerprint, by string, at time.Time) (string, []any)
	SelectRefreshedUntil(clusterID string) (string, []any)
	UpsertRefreshedUntil(clusterID string, at time.Time) (string, []any)
	ScanGroup(row interface{ Scan(...any) error }) (*ErrorGroup, error)

	SelectOpenEpisode(clusterID, fingerprint string) (string, []any)
	InsertEpisode(e *ErrorGroupEpisode) (string, []any)
	AddToEpisode(clusterID, fingerprint string, startedAt time.Time, n int64) (string, []any)
	FillEpisodeIncident(clusterID, fingerprint string, startedAt time.Time, incidentID string) (string, []any)
	CloseQuietEpisodes(clusterID string, quietSince time.Time) (string, []any)
	SelectEpisodes(clusterID, fingerprint string, limit int) (string, []any)
	ScanEpisode(row interface{ Scan(...any) error }) (*ErrorGroupEpisode, error)
	SelectEpisodeSummaries(clusterID string) (string, []any)
	SelectIncidentFingerprints(clusterID, incidentID string) (string, []any)
	ScanEpisodeSummary(row interface{ Scan(...any) error }) (*ErrorEpisodeSummary, error)

	// DeleteBefore 依次执行的几条删除，每条只有一个参数：截止时刻
	DeleteBefore() []string
}
