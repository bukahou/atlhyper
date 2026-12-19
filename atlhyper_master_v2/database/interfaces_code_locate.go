package database

import (
	"context"
	"time"
)

// ImageMeta 按镜像摘要读到的 OCI 标注（见 codelocate/imagemeta）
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
