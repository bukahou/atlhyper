package releasecompare

import (
	"context"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// LatestRelease 服务在 [from, to] 里最近的一次发布，带前后对比与现在怎么样；这段时间没有发布、认不出工作负载、没有快照时为 nil。
// 与发布卡片同一份数：两段服务统计走同一条查询通道与缓存
func (c *Comparer) LatestRelease(ctx context.Context, clusterID, namespace, name string, from, to time.Time) (*model.LatestRelease, error) {
	snap, _, items, err := c.rollouts(ctx, clusterID, namespace, name, from, to)
	if errors.Is(err, ErrNoSnapshot) || err == nil && len(items) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	it := items[0]
	at, err := time.Parse(time.RFC3339, it.At)
	if err != nil {
		return nil, fmt.Errorf("发布时刻 %q: %w", it.At, err)
	}
	out := &model.LatestRelease{ServiceRelease: model.ServiceRelease{At: it.At, Change: it, Compare: c.judge(ctx, snap, clusterID, namespace, name, it, at, c.d.Now().UTC())}}
	out.Now = nowOf(out.Compare.Verdict, snap, namespace, name)
	return out, nil
}

// nowOf 现在怎么样；现在的请求太少说不出时为空串
func nowOf(v *model.ReleaseVerdict, snap *cluster.ClusterSnapshot, namespace, name string) string {
	if snap.OTel == nil {
		return ""
	}
	if st := nowVersus(v, snap, model.CheckedService{Namespace: namespace, Name: name}); st != model.ReleaseUnclear {
		return st
	}
	return ""
}
