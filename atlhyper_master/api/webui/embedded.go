//go:build webui

package webui

import (
	"embed"
	"io/fs"
)

// 写明 index.html.gz：页面没有放进来时编译就失败，不会出一个没有页面的主控
//
//go:embed all:dist dist/index.html.gz
var embedded embed.FS

// Embedded 编进来的页面；没有编进来（编译时没加 -tags webui）时为 nil
func Embedded() fs.FS {
	pages, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // 只有目录名写错才会
	}
	return pages
}
