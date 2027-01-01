package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type codeLocateDialect struct{}

func (d *Dialect) CodeLocate() database.CodeLocateDialect { return &codeLocateDialect{} }

const imageMetaCols = `digest, platform, repository, source, revision, source_from, revision_from, status, attempts, fetched_at`

func (d *codeLocateDialect) SelectImageMeta() (string, []any) {
	return `SELECT ` + imageMetaCols + ` FROM image_meta`, nil
}

func (d *codeLocateDialect) UpsertImageMeta(m database.ImageMeta) (string, []any) {
	return `INSERT INTO image_meta (` + imageMetaCols + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(digest, platform) DO UPDATE SET
			repository = excluded.repository, source = excluded.source, revision = excluded.revision,
			source_from = excluded.source_from, revision_from = excluded.revision_from,
			status = excluded.status, attempts = excluded.attempts, fetched_at = excluded.fetched_at`,
		[]any{m.Digest, m.Platform, m.Repository, m.Source, m.Revision, m.SourceFrom, m.RevisionFrom, m.Status, m.Attempts, portable.UTCStamp(m.FetchedAt)}
}

func (d *codeLocateDialect) ScanImageMeta(row interface{ Scan(...any) error }) (database.ImageMeta, error) {
	var m database.ImageMeta
	var fetched string
	if err := row.Scan(&m.Digest, &m.Platform, &m.Repository, &m.Source, &m.Revision, &m.SourceFrom, &m.RevisionFrom, &m.Status, &m.Attempts, &fetched); err != nil {
		return m, err
	}
	at, err := time.Parse(time.RFC3339, fetched)
	if err != nil {
		return m, fmt.Errorf("镜像标注的 fetched_at %q: %w", fetched, err)
	}
	m.FetchedAt = at
	return m, nil
}

const workloadRevisionCols = `cluster_id, k8s_namespace, kind, workload, container, digest, image_ref, first_seen, last_seen`

// UpsertWorkloadRevision 第一次看到的时刻只在新建时写；最后看到的只往后推（RFC 3339 UTC 按字面即按时间）
func (d *codeLocateDialect) UpsertWorkloadRevision(r database.WorkloadRevision) (string, []any) {
	return `INSERT INTO workload_revisions (` + workloadRevisionCols + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, k8s_namespace, kind, workload, container, digest) DO UPDATE SET
			image_ref = CASE WHEN excluded.last_seen > workload_revisions.last_seen THEN excluded.image_ref ELSE workload_revisions.image_ref END,
			last_seen = max(workload_revisions.last_seen, excluded.last_seen)`,
		[]any{r.ClusterID, r.K8sNamespace, r.Kind, r.Workload, r.Container, r.Digest, r.ImageRef, portable.UTCStamp(r.FirstSeen), portable.UTCStamp(r.LastSeen)}
}

func (d *codeLocateDialect) SelectWorkloadRevisions(clusterID, k8sNamespace, kind, workload string, limit int) (string, []any) {
	return `SELECT ` + workloadRevisionCols + ` FROM workload_revisions
		WHERE cluster_id = ? AND k8s_namespace = ? AND kind = ? AND workload = ?
		ORDER BY last_seen DESC, first_seen DESC, container, digest LIMIT ?`,
		[]any{clusterID, k8sNamespace, kind, workload, limit}
}

func (d *codeLocateDialect) ScanWorkloadRevision(row interface{ Scan(...any) error }) (database.WorkloadRevision, error) {
	var r database.WorkloadRevision
	var first, last string
	if err := row.Scan(&r.ClusterID, &r.K8sNamespace, &r.Kind, &r.Workload, &r.Container, &r.Digest, &r.ImageRef, &first, &last); err != nil {
		return r, err
	}
	var err error
	if r.FirstSeen, err = time.Parse(time.RFC3339, first); err != nil {
		return r, fmt.Errorf("版本历史的 first_seen %q: %w", first, err)
	}
	if r.LastSeen, err = time.Parse(time.RFC3339, last); err != nil {
		return r, fmt.Errorf("版本历史的 last_seen %q: %w", last, err)
	}
	return r, nil
}

func (d *codeLocateDialect) DeleteWorkloadRevisionsSeenBefore(before time.Time) (string, []any) {
	return `DELETE FROM workload_revisions WHERE last_seen < ?`, []any{portable.UTCStamp(before)}
}

var _ database.CodeLocateDialect = (*codeLocateDialect)(nil)
