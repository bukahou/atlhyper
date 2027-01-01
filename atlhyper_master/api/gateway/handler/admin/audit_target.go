package admin

import (
	"context"
	"strconv"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
)

// recordCreatedID 新建成功后把新对象的编号交给审计当对象：编号在响应里、不在路径上，
// 与修改、删除时路径上的 {id} 同一种写法
func recordCreatedID(ctx context.Context, id int64) {
	middleware.RecordAuditTarget(ctx, "", strconv.FormatInt(id, 10))
}
