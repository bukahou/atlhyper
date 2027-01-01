package service

import "AtlHyper/atlhyper_master/shared/aiops"

// QueryNearLimit 还没出事、已经贴着上限的
type QueryNearLimit interface {
	// MemoryNearLimit 内存一直贴着上限的各容器，最要紧的在前（AIOps 没开时为空）
	MemoryNearLimit(clusterID string) []aiops.MemoryNearLimit
}
