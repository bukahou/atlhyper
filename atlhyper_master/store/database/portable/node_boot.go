package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type NodeBootDialect struct{}

const NodeBootCols = `cluster_id, node, boot_id, kernel_version, seen_at`

func (d *NodeBootDialect) ListByCluster(clusterID string) (string, []any) {
	return `SELECT ` + NodeBootCols + ` FROM node_boots WHERE cluster_id = ? ORDER BY node`, []any{clusterID}
}

func (d *NodeBootDialect) ScanRow(row interface{ Scan(...any) error }) (database.NodeBoot, error) {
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
