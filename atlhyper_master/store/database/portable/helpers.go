// 几张表共用的小函数
package portable

// BoolToInt 真假存成整数列的 1 与 0
func BoolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
