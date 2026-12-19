// Package live 线上跑的是哪个版本：服务身份 → 落点（serviceresolve，K8s 对象一律按落点的 K8s 命名空间找）→ Pod →
// 应用容器 → 镜像摘要；以及每个工作负载跑过哪些摘要的版本历史（workload_revisions）。
package live
