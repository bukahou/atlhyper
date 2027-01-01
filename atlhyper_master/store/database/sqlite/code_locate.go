package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type codeLocateDialect struct{ portable.CodeLocateDialect }

func (d *Dialect) CodeLocate() database.CodeLocateDialect { return &codeLocateDialect{} }

func (d *codeLocateDialect) UpsertImageMeta(m database.ImageMeta) (string, []any) {
	return `INSERT INTO image_meta (` + portable.ImageMetaCols + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(digest, platform) DO UPDATE SET
			repository = excluded.repository, source = excluded.source, revision = excluded.revision,
			source_from = excluded.source_from, revision_from = excluded.revision_from,
			status = excluded.status, attempts = excluded.attempts, fetched_at = excluded.fetched_at`,
		[]any{m.Digest, m.Platform, m.Repository, m.Source, m.Revision, m.SourceFrom, m.RevisionFrom, m.Status, m.Attempts, portable.UTCStamp(m.FetchedAt)}
}

// UpsertWorkloadRevision 第一次看到的时刻只在新建时写；最后看到的只往后推（RFC 3339 UTC 按字面即按时间）
func (d *codeLocateDialect) UpsertWorkloadRevision(r database.WorkloadRevision) (string, []any) {
	return `INSERT INTO workload_revisions (` + portable.WorkloadRevisionCols + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, k8s_namespace, kind, workload, container, digest) DO UPDATE SET
			image_ref = CASE WHEN excluded.last_seen > workload_revisions.last_seen THEN excluded.image_ref ELSE workload_revisions.image_ref END,
			last_seen = max(workload_revisions.last_seen, excluded.last_seen)`,
		[]any{r.ClusterID, r.K8sNamespace, r.Kind, r.Workload, r.Container, r.Digest, r.ImageRef, portable.UTCStamp(r.FirstSeen), portable.UTCStamp(r.LastSeen)}
}

var _ database.CodeLocateDialect = (*codeLocateDialect)(nil)
