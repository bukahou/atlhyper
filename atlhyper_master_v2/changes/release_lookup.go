package changes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// minCommitLen 提交号至少几位才认（记下的是前 7 位）；分支名、Helm 版本这类不是提交号的不认
const minCommitLen = 7

// SyncedReleaseOf 工作负载在 [from, to] 之内最近一次由同步带来、带提交号的发布（AIOps 引擎按它归「同一次发布带出的几起」）；
// 没有为 nil。来源只认 Argo CD 同步且记下了应用与提交号的：手动改、认不出来源的不算
func (r *ChangeRecorder) SyncedReleaseOf(ctx context.Context, clusterID, workloadKey string, from, to time.Time) (*aiops.SyncedRelease, error) {
	if r.repo == nil || workloadKey == "" {
		return nil, nil
	}
	rows, err := r.repo.List(ctx, database.ChangeEventQuery{ClusterID: clusterID, EntityKey: workloadKey, Kinds: []string{KindRollout},
		Origins: []string{OriginArgoCD}, Since: from.UTC(), Until: to.UTC().Add(time.Second), Limit: 10})
	if err != nil {
		return nil, fmt.Errorf("读发布记录: %w", err)
	}
	for _, row := range rows { // 按时间倒序：取最近的一条带提交号的
		var d struct {
			ArgoApp      string `json:"argoApp"`
			ArgoRevision string `json:"argoRevision"`
		}
		if json.Unmarshal([]byte(row.Detail), &d) != nil || d.ArgoApp == "" || !isCommit(d.ArgoRevision) {
			continue
		}
		return &aiops.SyncedRelease{Origin: OriginArgoCD, App: d.ArgoApp, Revision: d.ArgoRevision}, nil
	}
	return nil, nil
}

// isCommit 是不是提交号（十六进制、至少 minCommitLen 位）
func isCommit(rev string) bool {
	return len(rev) >= minCommitLen && strings.Trim(rev, "0123456789abcdef") == ""
}

// LastRolloutAt 工作负载在 [from, to] 之内最近一次发布（模板变化）记下的时刻；没有时 ok = false。
// 记的是比出变化那份快照的时刻，比模板真正变化晚至多一个快照间隔
func (r *ChangeRecorder) LastRolloutAt(ctx context.Context, clusterID, workloadKey string, from, to time.Time) (time.Time, bool, error) {
	if r.repo == nil || workloadKey == "" {
		return time.Time{}, false, nil
	}
	rows, err := r.repo.List(ctx, database.ChangeEventQuery{ClusterID: clusterID, EntityKey: workloadKey, Kinds: []string{KindRollout},
		Since: from.UTC(), Until: to.UTC().Add(time.Second), Limit: 1})
	if err != nil {
		return time.Time{}, false, fmt.Errorf("读发布记录: %w", err)
	}
	if len(rows) == 0 {
		return time.Time{}, false, nil
	}
	return rows[0].At, true, nil
}
