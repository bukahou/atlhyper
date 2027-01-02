package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// firstClusterSettingKey 不再自动登记的记号存在 settings 表里的键（值是当时配置的集群 ID）
const firstClusterSettingKey = "cluster.first_registration"

// FirstClusterOutcome 首次登记的结果
type FirstClusterOutcome string

const (
	FirstClusterRegistered FirstClusterOutcome = "registered"  // 登记了
	FirstClusterExists     FirstClusterOutcome = "exists"      // 登记表里已有集群，没动
	FirstClusterDoneBefore FirstClusterOutcome = "done_before" // 登记表是空的，但以前有过登记、后来被删掉了，没动
)

// RegisterFirstCluster 从来没有登记过集群时登记这一个，连同它的令牌（哈希）一起写。
//
// 登记、令牌、「不再自动登记」的记号在同一个事务里：写到一半断电不会留下一个没有令牌的登记（那样 Agent 永远进不来）。
// 记号是为了删除登记之后不再自动登记：删除登记时作废的令牌不能因为重启又能用。
// 起来时已经有登记的（人先登记过、或还原了旧库）同样写记号：那些登记以后被删掉，也不该由这里补上
func RegisterFirstCluster(ctx context.Context, db *database.DB, dialect database.Dialect, cluster *database.Cluster) (FirstClusterOutcome, error) {
	marker, err := json.Marshal(cluster.ClusterID)
	if err != nil {
		return "", err
	}
	return oneAtATimeWith(ctx, db.Conn, dialect.WriteTurn(), turnFirstCluster, func(tx *sql.Tx) (FirstClusterOutcome, bool, error) {
		query, args := dialect.Cluster().SelectAll()
		registered, err := hasRow(ctx, tx, query, args...)
		if err != nil {
			return "", false, fmt.Errorf("读取集群登记: %w", err)
		}
		query, args = dialect.Settings().SelectByKey(firstClusterSettingKey)
		marked, err := hasRow(ctx, tx, query, args...)
		if err != nil {
			return "", false, fmt.Errorf("读取首次登记的记号: %w", err)
		}
		switch {
		case registered && marked:
			return FirstClusterExists, false, nil
		case marked:
			return FirstClusterDoneBefore, false, nil
		}
		writeMarker := func() (string, []any) {
			return dialect.Settings().Upsert(&database.Setting{Key: firstClusterSettingKey, Value: string(marker),
				Description: "安装时给的集群；有这一行就不再自动登记（登记过，或当时已经有别的登记）"})
		}
		if registered {
			query, args := writeMarker()
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return "", false, err
			}
			return FirstClusterExists, true, nil
		}

		now := time.Now()
		issuedAt := now
		if cluster.TokenIssuedAt != nil {
			issuedAt = *cluster.TokenIssuedAt
		}
		writes := []func() (string, []any){
			func() (string, []any) { return dialect.Cluster().Insert(cluster, now) },
			func() (string, []any) {
				return dialect.Cluster().UpdateToken(cluster.ClusterID, cluster.TokenHash, cluster.TokenPrefix, issuedAt, now)
			},
			writeMarker,
		}
		for _, write := range writes {
			query, args := write()
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return "", false, err
			}
		}
		return FirstClusterRegistered, true, nil
	})
}

func hasRow(ctx context.Context, tx *sql.Tx, query string, args ...any) (bool, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}
