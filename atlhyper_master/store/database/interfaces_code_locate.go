package database

import (
	"context"
	"time"
)

// ImageMeta 按镜像摘要读到的 OCI 标注（见 code/codelocate/imagemeta）
type ImageMeta struct {
	Digest string
	// Platform 多架构索引按哪个平台选的清单（os/arch[/variant]）；单架构镜像为空串
	Platform   string
	Repository string
	Source     string
	Revision   string
	// SourceFrom / RevisionFrom 在哪读到的（索引的标注、清单的标注、配置的标签）；没读到为空串
	SourceFrom   string
	RevisionFrom string
	Status       string
	// Attempts 读失败的次数（读到了为 0）；按它退避
	Attempts  int
	FetchedAt time.Time
}

// WorkloadRevision 一个工作负载的一个容器跑过的一个镜像摘要
type WorkloadRevision struct {
	ClusterID    string
	K8sNamespace string
	Kind         string // Deployment / StatefulSet / DaemonSet
	Workload     string
	Container    string
	Digest       string
	// ImageRef 最后看到时 Pod spec 里写的镜像引用（标签 / 标签@摘要）
	ImageRef  string
	FirstSeen time.Time
	LastSeen  time.Time
}

// CodeLocateRepository 代码来源：镜像标注的缓存与工作负载的版本历史
type CodeLocateRepository interface {
	// ListImageMeta 全部镜像标注（启动时读回内存）
	ListImageMeta(ctx context.Context) ([]ImageMeta, error)
	// UpsertImageMeta 同一个（摘要，平台）整行替换
	UpsertImageMeta(ctx context.Context, m ImageMeta) error

	// UpsertWorkloadRevisions 一批版本历史：新的写一行；已有的只把最后看到的时刻往后推、更新镜像引用（第一次看到的时刻不变）。一个事务里写完
	UpsertWorkloadRevisions(ctx context.Context, rows []WorkloadRevision) error
	// ListWorkloadRevisions 一个工作负载的版本历史，最后看到的在前，最多 limit 行
	ListWorkloadRevisions(ctx context.Context, clusterID, k8sNamespace, kind, workload string, limit int) ([]WorkloadRevision, error)
	// DeleteWorkloadRevisionsSeenBefore 删掉 before 之前就再没看到的，返回删除的行数
	DeleteWorkloadRevisionsSeenBefore(ctx context.Context, before time.Time) (int64, error)
}

// CodeLocateDialect 代码来源的 SQL 方言
type CodeLocateDialect interface {
	SelectImageMeta() (query string, args []any)
	UpsertImageMeta(m ImageMeta) (query string, args []any)
	ScanImageMeta(row interface{ Scan(...any) error }) (ImageMeta, error)

	UpsertWorkloadRevision(r WorkloadRevision) (query string, args []any)
	SelectWorkloadRevisions(clusterID, k8sNamespace, kind, workload string, limit int) (query string, args []any)
	ScanWorkloadRevision(row interface{ Scan(...any) error }) (WorkloadRevision, error)
	DeleteWorkloadRevisionsSeenBefore(before time.Time) (query string, args []any)
}

// CodeRegistration 代码来源的一条人工登记：（服务命名空间，服务名，环境）→ 仓库与仓库里的子目录
type CodeRegistration struct {
	Namespace string // 链路里的服务命名空间（⛔ 不是 K8s 命名空间）
	Service   string
	// Env 只对这个环境的服务（空串 = 只对没报环境的）；nil = 各环境都算
	Env       *string
	Repo      string // owner/name
	Subdir    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CodeRegistrationRepository 代码来源的人工登记
type CodeRegistrationRepository interface {
	// List 全部登记（按命名空间、服务名、环境排序，各环境都算的在前）
	List(ctx context.Context) ([]CodeRegistration, error)
	// Upsert 一批：同一个（服务，环境）替换仓库与子目录（第一次登记的时刻不变）；一个事务里写完，失败时一行都不写
	Upsert(ctx context.Context, rows []CodeRegistration) error
	// Delete 删一条（env 为 nil 删「各环境都算」那条）；返回删了没有
	Delete(ctx context.Context, namespace, service string, env *string) (bool, error)
}

// CodeRegistrationDialect 人工登记的 SQL 方言
type CodeRegistrationDialect interface {
	SelectAll() (query string, args []any)
	Upsert(r CodeRegistration) (query string, args []any)
	Delete(namespace, service string, env *string) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (CodeRegistration, error)
}
