// summary_fields.go 从 K8s API 的 JSON 里取一个字段，与时刻换算成年龄。

package command

import (
	"fmt"
	"math"
	"time"
)

// ============================================================
// 辅助函数
// ============================================================

func getStr(m map[string]interface{}, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func getFloat(m map[string]interface{}, key string) float64 {
	if v, ok := m[key].(float64); ok {
		return v
	}
	return 0
}

// nestedStr 安全获取嵌套字符串
func nestedStr(m map[string]interface{}, keys ...string) string {
	current := interface{}(m)
	for _, key := range keys {
		cm, ok := current.(map[string]interface{})
		if !ok {
			return ""
		}
		current = cm[key]
	}
	if s, ok := current.(string); ok {
		return s
	}
	return ""
}

// nestedInt 安全获取嵌套整数
func nestedInt(m map[string]interface{}, keys ...string) int {
	current := interface{}(m)
	for _, key := range keys {
		cm, ok := current.(map[string]interface{})
		if !ok {
			return 0
		}
		current = cm[key]
	}
	if f, ok := current.(float64); ok {
		return int(f)
	}
	return 0
}

// nestedBool 安全获取嵌套布尔值
func nestedBool(m map[string]interface{}, keys ...string) bool {
	current := interface{}(m)
	for _, key := range keys {
		cm, ok := current.(map[string]interface{})
		if !ok {
			return false
		}
		current = cm[key]
	}
	if b, ok := current.(bool); ok {
		return b
	}
	return false
}

// nestedSlice 安全获取嵌套切片
func nestedSlice(m map[string]interface{}, keys ...string) []interface{} {
	current := interface{}(m)
	for _, key := range keys {
		cm, ok := current.(map[string]interface{})
		if !ok {
			return nil
		}
		current = cm[key]
	}
	if s, ok := current.([]interface{}); ok {
		return s
	}
	return nil
}

// nestedMap 安全获取嵌套 map
func nestedMap(m map[string]interface{}, keys ...string) map[string]interface{} {
	current := interface{}(m)
	for _, key := range keys {
		cm, ok := current.(map[string]interface{})
		if !ok {
			return nil
		}
		current = cm[key]
	}
	if cm, ok := current.(map[string]interface{}); ok {
		return cm
	}
	return nil
}

// formatAge 将时间戳格式化为年龄字符串 (如 "5d", "3h", "12m")
func formatAge(timestamp string) string {
	if timestamp == "" {
		return "<unknown>"
	}
	t, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return "<unknown>"
	}
	d := time.Since(t)
	if d < 0 {
		return "0s"
	}

	days := int(math.Floor(d.Hours() / 24))
	if days > 0 {
		return fmt.Sprintf("%dd", days)
	}
	hours := int(math.Floor(d.Hours()))
	if hours > 0 {
		return fmt.Sprintf("%dh", hours)
	}
	minutes := int(math.Floor(d.Minutes()))
	if minutes > 0 {
		return fmt.Sprintf("%dm", minutes)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}
