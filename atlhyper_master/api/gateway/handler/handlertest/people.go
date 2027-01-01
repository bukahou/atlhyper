package handlertest

import (
	"context"
)

// PageNames 编号 7 的那个人没有名字
type PageNames struct{}

func (PageNames) NameForPages(_ context.Context, recorded string) string {
	if recorded == "#7" {
		return "lin@example.com"
	}
	return recorded
}
