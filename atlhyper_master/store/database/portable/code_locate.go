package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type CodeLocateDialect struct{}

const ImageMetaCols = `digest, platform, repository, source, revision, source_from, revision_from, status, attempts, fetched_at`

func (d *CodeLocateDialect) SelectImageMeta() (string, []any) {
	return `SELECT ` + ImageMetaCols + ` FROM image_meta`, nil
}

func (d *CodeLocateDialect) ScanImageMeta(row interface{ Scan(...any) error }) (database.ImageMeta, error) {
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

const WorkloadRevisionCols = `cluster_id, k8s_namespace, kind, workload, container, digest, image_ref, first_seen, last_seen`

func (d *CodeLocateDialect) SelectWorkloadRevisions(clusterID, k8sNamespace, kind, workload string, limit int) (string, []any) {
	return `SELECT ` + WorkloadRevisionCols + ` FROM workload_revisions
		WHERE cluster_id = ? AND k8s_namespace = ? AND kind = ? AND workload = ?
		ORDER BY last_seen DESC, first_seen DESC, container, digest LIMIT ?`,
		[]any{clusterID, k8sNamespace, kind, workload, limit}
}

func (d *CodeLocateDialect) ScanWorkloadRevision(row interface{ Scan(...any) error }) (database.WorkloadRevision, error) {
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

func (d *CodeLocateDialect) DeleteWorkloadRevisionsSeenBefore(before time.Time) (string, []any) {
	return `DELETE FROM workload_revisions WHERE last_seen < ?`, []any{UTCStamp(before)}
}
