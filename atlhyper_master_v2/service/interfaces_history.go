package service

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// QueryHistory 更长的历史：主控自己存着的，按小时留 90 天、按天留 1 年（天数见 history.KeepHours、history.KeepDays）。
// 不向 Station 查。14 天以内、还在 90 天里的按小时，其余按天；没有数的那一格不出点
type QueryHistory interface {
	// MachineHistory 一台机器（K8s 的节点按节点名，外面的机器按 machine.HostID）从 from 到 to 的曲线，键与现查时的同一组。
	// 没有这台的读数时各条都是空的
	MachineHistory(ctx context.Context, clusterID, node string, from, to time.Time) (*model.NodeMetricsHistoryResponse, error)
	// ServiceHistory 一个服务从 from 到 to 的请求数、失败、延迟，与整段合起来的。快照里已经没有的服务只要存着就给；
	// 存着的里从来没有它时为 nil
	ServiceHistory(ctx context.Context, clusterID, service string, scope apm.ServiceScope, from, to time.Time) (*model.ServiceHistory, error)
}
