package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type nodeBootDialect struct{}

func (d *Dialect) NodeBoot() database.NodeBootDialect { return &nodeBootDialect{} }

const nodeBootCols = `cluster_id, node, boot_id, kernel_version, seen_at`

func (d *nodeBootDialect) ListByCluster(clusterID string) (string, []any) {
	return `SELECT ` + nodeBootCols + ` FROM node_boots WHERE cluster_id = ? ORDER BY node`, []any{clusterID}
}

func (d *nodeBootDialect) Upsert(b database.NodeBoot) (string, []any) {
	return `INSERT INTO node_boots (` + nodeBootCols + `) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, node) DO UPDATE SET
			boot_id = excluded.boot_id,
			kernel_version = excluded.kernel_version,
			seen_at = excluded.seen_at`,
		[]any{b.ClusterID, b.Node, b.BootID, b.KernelVersion, portable.UTCStamp(b.SeenAt)}
}

func (d *nodeBootDialect) ScanRow(row interface{ Scan(...any) error }) (database.NodeBoot, error) {
	var b database.NodeBoot
	var seenAt string
	if err := row.Scan(&b.ClusterID, &b.Node, &b.BootID, &b.KernelVersion, &seenAt); err != nil {
		return b, err
	}
	t, err := time.Parse(time.RFC3339, seenAt)
	if err != nil {
		return b, fmt.Errorf("节点开机编号的 seen_at %q: %w", seenAt, err)
	}
	b.SeenAt = t
	return b, nil
}

var _ database.NodeBootDialect = (*nodeBootDialect)(nil)
