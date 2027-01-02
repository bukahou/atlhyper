package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type codeLocateDialect struct{ portable.CodeLocateDialect }

func (d *Dialect) CodeLocate() database.CodeLocateDialect { return &codeLocateDialect{} }

func (d *codeLocateDialect) UpsertImageMeta(m database.ImageMeta) (string, []any) {
	return `INSERT INTO image_meta (` + portable.ImageMetaCols + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			repository = VALUES(repository), source = VALUES(source), revision = VALUES(revision),
			source_from = VALUES(source_from), revision_from = VALUES(revision_from),
			status = VALUES(status), attempts = VALUES(attempts), fetched_at = VALUES(fetched_at)`,
		[]any{m.Digest, m.Platform, m.Repository, m.Source, m.Revision, m.SourceFrom, m.RevisionFrom, m.Status, m.Attempts, portable.UTCStamp(m.FetchedAt)}
}

// UpsertWorkloadRevision 第一次看到的时刻只在新建时写；最后看到的只往后推（RFC 3339 UTC 按字面即按时间）
func (d *codeLocateDialect) UpsertWorkloadRevision(r database.WorkloadRevision) (string, []any) {
	return `INSERT INTO workload_revisions (` + portable.WorkloadRevisionCols + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			image_ref = CASE WHEN VALUES(last_seen) > workload_revisions.last_seen THEN VALUES(image_ref) ELSE workload_revisions.image_ref END,
			last_seen = GREATEST(workload_revisions.last_seen, VALUES(last_seen))`,
		[]any{r.ClusterID, r.K8sNamespace, r.Kind, r.Workload, r.Container, r.Digest, r.ImageRef, portable.UTCStamp(r.FirstSeen), portable.UTCStamp(r.LastSeen)}
}

var _ database.CodeLocateDialect = (*codeLocateDialect)(nil)
