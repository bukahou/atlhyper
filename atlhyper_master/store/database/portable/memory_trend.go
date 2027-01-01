package portable

type MemoryTrendDialect struct{}

func (MemoryTrendDialect) SelectAll() (string, []any) {
	return `SELECT cluster_id, trends FROM aiops_memory_trends`, nil
}
