package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type nodeBootDialect struct{ portable.NodeBootDialect }

func (d *Dialect) NodeBoot() database.NodeBootDialect { return &nodeBootDialect{} }

func (d *nodeBootDialect) Upsert(b database.NodeBoot) (string, []any) {
	return `INSERT INTO node_boots (` + portable.NodeBootCols + `) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			boot_id = VALUES(boot_id),
			kernel_version = VALUES(kernel_version),
			seen_at = VALUES(seen_at)`,
		[]any{b.ClusterID, b.Node, b.BootID, b.KernelVersion, portable.UTCStamp(b.SeenAt)}
}

var _ database.NodeBootDialect = (*nodeBootDialect)(nil)
