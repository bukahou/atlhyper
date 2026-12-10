package handler

import (
	"fmt"
	"net/url"
	"strconv"
)

// ParseBoolQuery 读规格里 type: boolean 的查询参数：没给 = false；按 strconv.ParseBool 认
// true / false、1 / 0、t / f 及其大小写写法；认不出的值返回错误（不静默当成 false）
func ParseBoolQuery(q url.Values, key string) (bool, error) {
	raw := q.Get(key)
	if raw == "" {
		return false, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s 只能是 true 或 false", key)
	}
	return v, nil
}
