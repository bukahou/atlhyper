package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type mcpRequestDialect struct{}

func (d *Dialect) MCPRequest() database.MCPRequestDialect { return &mcpRequestDialect{} }

func (d *mcpRequestDialect) Count(now time.Time) (string, []any) {
	return `SELECT COUNT(*), COALESCE(SUM(expires_at <= ?), 0) FROM idp_mcp_requests`, []any{now.Unix()}
}

func (d *mcpRequestDialect) DeleteExpired(now time.Time) (string, []any) {
	return `DELETE FROM idp_mcp_requests WHERE expires_at <= ?`, []any{now.Unix()}
}

var _ database.MCPRequestDialect = (*mcpRequestDialect)(nil)
