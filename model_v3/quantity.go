package model_v3

import (
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"
)

// ParseCPU K8s 的 CPU 数量（"500m"、"1.5"、"123456789n"、"250u" …）→ 毫核，不足一毫核的舍去。
// 空串是没写：0、true；认不出的写法：0、false（不知道是多少，⛔ 不当 0 用）
func ParseCPU(s string) (milli int64, ok bool) {
	q, set, ok := parseQuantity(s)
	if !set {
		return 0, ok
	}
	return q.ScaledValue(resource.Nano) / 1_000_000, true
}

// ParseMemory K8s 的内存数量（"512Mi"、"65536k"、"1G"、"1e9" …）→ 字节。空串与认不出的写法同 ParseCPU
func ParseMemory(s string) (bytes int64, ok bool) {
	q, set, ok := parseQuantity(s)
	if !set {
		return 0, ok
	}
	return q.Value(), true
}

// parseQuantity 按 K8s 自己的数量写法解析：set = 解析出了一个数；没有时 ok 说明是没写（true）还是认不出（false）
func parseQuantity(s string) (q resource.Quantity, set, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return q, false, true
	}
	q, err := resource.ParseQuantity(s)
	return q, err == nil, err == nil
}

// SameQuantity 两个数量是不是同一个值（"1Gi" 与 "1024Mi" 是；K8s 存的时候会改写成规范写法、向上取到千分之一）。
// 有一个认不出时按原样的字比：两个不同的认不出的写法不算相同
func SameQuantity(a, b string) bool {
	qa, setA, _ := parseQuantity(a)
	qb, setB, _ := parseQuantity(b)
	if !setA || !setB {
		return strings.TrimSpace(a) == strings.TrimSpace(b)
	}
	qa.RoundUp(resource.Milli)
	qb.RoundUp(resource.Milli)
	return qa.Cmp(qb) == 0
}
