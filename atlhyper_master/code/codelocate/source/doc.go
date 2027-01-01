// Package source 服务的代码来源：几条发现路各给什么、怎么合成一份（规则只在这个包里）。
//
// 只认公开标准：OCI 镜像标注 org.opencontainers.image.source / .revision（及 OCI 文档允许的 org.label-schema 旧名）、
// OTel 资源属性 vcs.repository.url.full / vcs.ref.head.revision、service.version 与镜像标签末尾的提交号；人工登记只作补充。
// 合并：仓库 = 镜像 > 资源属性 > 登记；提交 = 镜像 > 资源属性 > 版本号；子目录只来自登记；登记与自动发现不一致时标冲突、两边都给。
// 每一项都带依据（Basis*）。纯函数，不读库、不调外部。
package source

import "AtlHyper/atlhyper_master/shared/model"

// 依据：这一项靠什么认出来的
const (
	BasisImage        = "image"        // 镜像标注（OCI）
	BasisResource     = "resource"     // 应用自报的资源属性（OTel vcs.*）
	BasisVersion      = "version"      // 镜像标签或 service.version 末尾的提交号
	BasisRegistration = "registration" // 人工登记
)

// 服务的代码来源状态（值与接口里的同一份：model.CodeState*）
const (
	StateFound   = model.CodeStateFound   // 仓库与线上提交都有
	StatePartial = model.CodeStatePartial // 缺一样
	StateNone    = model.CodeStateNone    // 都没有
)

// 缺什么
const (
	MissingRepo     = "repo"
	MissingRevision = "revision"
)
