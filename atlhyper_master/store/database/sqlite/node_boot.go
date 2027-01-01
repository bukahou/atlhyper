package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type nodeBootDialect struct{ portable.NodeBootDialect }

func (d *Dialect) NodeBoot() database.NodeBootDialect { return &nodeBootDialect{} }

func (d *nodeBootDialect) Upsert(b database.NodeBoot) (string, []any) {
	return `INSERT INTO node_boots (` + portable.NodeBootCols + `) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, node) DO UPDATE SET
			boot_id = excluded.boot_id,
			kernel_version = excluded.kernel_version,
			seen_at = excluded.seen_at`,
		[]any{b.ClusterID, b.Node, b.BootID, b.KernelVersion, portable.UTCStamp(b.SeenAt)}
}

var _ database.NodeBootDialect = (*nodeBootDialect)(nil)
