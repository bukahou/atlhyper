// Package imagemeta 按镜像摘要读 OCI 标注（org.opencontainers.image.source / .revision，及 OCI 文档允许的
// org.label-schema 旧名）：读镜像仓库的清单与配置，结果按摘要永久缓存（读失败的按次数退避重读）。
//
// 镜像仓库不是我们的：只在后台读（请求里只查缓存）、每次调用有超时、每轮有次数与并发上限、失败退避；
// 读的只有「按摘要读清单与配置」，⛔ 不按标签解析、不拉层。
package imagemeta

import (
	"context"
	"strings"
	"time"
)

// 读的结果
const (
	StatusOK           = "ok"            // 读到了，至少有 source 或 revision 一样
	StatusNoAnnotation = "no_annotation" // 读到了，两样都没有
	StatusUnauthorized = "unauthorized"  // 要凭据（私有镜像仓库，没有配）
	StatusNotFound     = "not_found"     // 镜像仓库里没有这个摘要
	StatusUnsupported  = "unsupported"   // 认不出的清单类型，或索引里没有这个平台
	StatusFailed       = "failed"        // 网络、超时、镜像仓库出错：按退避重读
)

// 标注在哪读到的
const (
	FromIndex    = "index_annotation"
	FromManifest = "manifest_annotation"
	FromConfig   = "config_label"
)

// OCI 标注的键：现行名在前，OCI 文档允许兼容的 label-schema 旧名在后
var (
	sourceKeys   = []string{"org.opencontainers.image.source", "org.label-schema.vcs-url"}
	revisionKeys = []string{"org.opencontainers.image.revision", "org.label-schema.vcs-ref"}
)

// Platform 节点的平台：多架构镜像的索引按它选清单
type Platform struct {
	OS, Architecture, Variant string
}

// String os/arch[/variant]；没有架构时为空串（不选，取不到平台就不读索引里的清单）
func (p Platform) String() string {
	if p.Architecture == "" {
		return ""
	}
	os := p.OS
	if os == "" {
		os = "linux"
	}
	s := os + "/" + p.Architecture
	if p.Variant != "" {
		s += "/" + p.Variant
	}
	return s
}

// UnknownPlatform 多架构索引、节点平台不知道时存的平台（不选清单，只记下索引上的标注）
const UnknownPlatform = "unknown"

// IndexKey 多架构索引按这个平台存的键：知道平台时 os/arch[/variant]，不知道时 UnknownPlatform
func (p Platform) IndexKey() string {
	if s := p.String(); s != "" {
		return s
	}
	return UnknownPlatform
}

// ParsePlatform os/arch[/variant] → Platform
func ParsePlatform(s string) Platform {
	parts := strings.SplitN(s, "/", 3)
	p := Platform{}
	if len(parts) >= 2 {
		p.OS, p.Architecture = parts[0], parts[1]
	}
	if len(parts) == 3 {
		p.Variant = parts[2]
	}
	return p
}

// Meta 一个摘要读到的结果
type Meta struct {
	Digest string
	// Platform 多架构索引按哪个平台存的（Platform.IndexKey）；单架构镜像为空串
	Platform   string
	Repository string
	Source     string
	Revision   string
	// SourceFrom / RevisionFrom 在哪读到的（From*）；没读到为空串
	SourceFrom   string
	RevisionFrom string
	Status       string
	Attempts     int
	FetchedAt    time.Time
}

// Fetcher 按摘要读一次（OCI 实现见 reader.go；测试用替身）。返回的 Platform 是实际用的（单架构为空串）
type Fetcher interface {
	FetchImageMeta(ctx context.Context, repository, digest string, platform Platform) Meta
}
