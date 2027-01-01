package service

import (
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/middleware"
)

// MiddlewareWatcher 认得出的数据库与缓存、各自现在怎样
type MiddlewareWatcher interface {
	// Observe 给它最近一批 Pod；到时候了它另起一路去看，不等看完
	Observe(pods []cluster.Pod)
	// Latest 最近一次看到的；还没有看过时是 nil
	Latest() *middleware.Report
}
