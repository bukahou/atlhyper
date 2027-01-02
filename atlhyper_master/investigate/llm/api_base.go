// api_base.go 人填的接口地址：末尾写不写版本都认。
package llm

import (
	"fmt"
	"net/url"
	"path"
	"strings"
)

// APIBase 人填的接口地址去掉末尾的接口版本（version，如 v1）与斜杠，版本由适配层自己接。
// 各家服务的说明有的写到主机为止、有的写到版本为止，两种写法是同一处。网址里的查询参数照留
func APIBase(baseURL, version string) (*url.URL, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("读不懂接口地址: %w", err)
	}
	if path.Base(u.Path) == version {
		u = u.JoinPath("..")
	}
	u.Path, u.RawPath = strings.TrimRight(u.Path, "/"), strings.TrimRight(u.RawPath, "/")
	return u, nil
}
