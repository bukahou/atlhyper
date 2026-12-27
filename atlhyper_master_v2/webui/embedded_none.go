//go:build !webui

package webui

import "io/fs"

// Embedded 编进来的页面；没有编进来（编译时没加 -tags webui）时为 nil
func Embedded() fs.FS { return nil }
