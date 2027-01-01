// entity_type.go 从实体键里取出类型。

package aiops

// ExtractEntityType 从 entityKey 提取实体类型
// key 格式: "namespace/type/name"
func ExtractEntityType(entityKey string) string {
	parts := splitEntityKey(entityKey)
	if len(parts) >= 2 {
		return parts[1]
	}
	return ""
}

// splitEntityKey 分割 entityKey
func splitEntityKey(key string) []string {
	var parts []string
	start := 0
	for i, c := range key {
		if c == '/' {
			parts = append(parts, key[start:i])
			start = i + 1
		}
	}
	parts = append(parts, key[start:])
	return parts
}
