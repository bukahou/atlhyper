// Package buildinfo 组件自报的版本。
//
// 镜像构建时由流水线注入（-ldflags "-X AtlHyper/common/buildinfo.version=<镜像标签> -X …commit=<提交>"），
// 与镜像标签一致；本地 go run / go build 没有注入时退回 Go 构建信息里的模块版本或提交，都没有则为 unknown。
package buildinfo

import "runtime/debug"

// 由 -ldflags -X 注入；⛔ 不在代码里写死
var (
	version string
	commit  string
)

// Unknown 取不到版本时的值
const Unknown = "unknown"

// Version 组件版本：注入值 → 模块版本 → 提交的前 12 位 → unknown
func Version() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return Unknown
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	if rev := revision(info); len(rev) >= 12 {
		return rev[:12]
	}
	return Unknown
}

// Commit 构建时的完整提交；取不到为空串
func Commit() string {
	if commit != "" {
		return commit
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		return revision(info)
	}
	return ""
}

func revision(info *debug.BuildInfo) string {
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	return ""
}
