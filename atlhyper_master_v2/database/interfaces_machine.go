package database

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Machine 一台不在 K8s 里的机器，归在一个集群下面
type Machine struct {
	ID        string
	ClusterID string
	Name      string // 同一个集群里没吊销的不重名
	// TokenHash 令牌的散列；明文只在签发时给一次
	TokenHash     string
	TokenIssuedAt time.Time
	SometimesOff  bool // 平时会关机：没有声音只记，不通知
	// Collect 收什么；Installed 那台机器上装的是哪一份、哪些读不了，还没送回来过为空串。都是 JSON，由 machines 包读写
	Collect    string
	Installed  string
	CreatedBy  string
	CreatedAt  time.Time
	LastSeenAt *time.Time // 最近一次收下它的数据；nil = 从来没有
	// SilentSince、SilentWith 现在没有声音的：从什么时候起、与哪一台是一起的（自己一台时是它自己）；nil、空串 = 有声音
	SilentSince *time.Time
	SilentWith  string
}

// MachineSilence 一次没有声音
type MachineSilence struct {
	StartedAt time.Time
	EndedAt   *time.Time // 又收到数据的时刻；nil = 还没有
}

var (
	ErrMachineExists       = errors.New("这个集群里已经有同名的机器")
	ErrMachineNotFound     = errors.New("没有这台机器")
	ErrMachineLimitReached = errors.New("机器的台数已达上限")
	ErrMachineItemNotFound = errors.New("这台机器上没有这一样")
)

// MachineRepository 不在 K8s 里的机器
type MachineRepository interface {
	// Create 登记一台。同一个集群里有同名的（没吊销的）返回 ErrMachineExists；这个集群已经有 limit 台时返回 ErrMachineLimitReached
	Create(ctx context.Context, m *Machine, limit int) error
	// ListLive 没吊销的全部，按集群、名字排
	ListLive(ctx context.Context) ([]*Machine, error)
	// SetSometimesOff、SetCollect、SetInstalled、SetToken、Revoke 不存在或已吊销的返回 ErrMachineNotFound
	SetSometimesOff(ctx context.Context, id string, sometimesOff bool) error
	SetCollect(ctx context.Context, id, collect string) error
	SetInstalled(ctx context.Context, id, installed string) error
	SetToken(ctx context.Context, id, tokenHash string, issuedAt time.Time) error
	Revoke(ctx context.Context, id string, at time.Time) error
	// NoteSeen 记下最近一次收下数据的时刻；已吊销的不记，不算错
	NoteSeen(ctx context.Context, id string, at time.Time) error

	// BeginSilence 记下一次没有声音；leadID 是同时没有声音的几台里领头的那一台。这台已经有一次没结束的时什么也不做。每台只留最近的几十次
	BeginSilence(ctx context.Context, machineID, leadID string, startedAt time.Time) error
	// EndSilence 没结束的那一次到这里为止；没有时什么也不做
	EndSilence(ctx context.Context, machineID string, endedAt time.Time) error
	// ListSilences 这台最近的几次，新的在前
	ListSilences(ctx context.Context, machineID string, limit int) ([]MachineSilence, error)
}

// MachineDialect SQL 方言
type MachineDialect interface {
	Insert(m *Machine, limit int) (query string, args []any)
	// CountByName 没吊销的、同一个集群同一个名字的有几台
	CountByName(clusterID, name string) (query string, args []any)
	SelectLive() (query string, args []any)
	ScanRow(rows *sql.Rows) (*Machine, error)
	UpdateSometimesOff(id string, sometimesOff bool) (query string, args []any)
	UpdateCollect(id, collect string) (query string, args []any)
	UpdateInstalled(id, installed string) (query string, args []any)
	UpdateToken(id, tokenHash string, issuedAt time.Time) (query string, args []any)
	Revoke(id string, at time.Time) (query string, args []any)
	UpdateSeen(id string, at time.Time) (query string, args []any)

	InsertSilence(machineID, leadID string, startedAt time.Time) (query string, args []any)
	TrimSilences(machineID string, keep int) (query string, args []any)
	CloseSilence(machineID string, endedAt time.Time) (query string, args []any)
	SelectSilences(machineID string, limit int) (query string, args []any)
	ScanSilence(rows *sql.Rows) (*MachineSilence, error)
}
