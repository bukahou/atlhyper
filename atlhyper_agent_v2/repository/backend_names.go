package repository

import "context"

// BackendNames 把入口写成一个拼起来的名字的后端（shop-checkout-8080@kubernetes）对回服务
type BackendNames interface {
	// ServiceOf 对得上唯一一个服务时给出 "namespace/service"；对不上、或对得上不止一个时 ok = false，⛔ 不猜
	ServiceOf(backend string) (serviceKey string, ok bool)
}

// BackendNameSource 现在集群里的服务与路由能对出哪些名字
type BackendNameSource interface {
	BackendNames(ctx context.Context) (BackendNames, error)
}
