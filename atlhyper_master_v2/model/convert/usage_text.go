package convert

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	model_v3 "AtlHyper/model_v3"
)

// byteUnits 字节按 1024 进位的单位（与页面上 formatBytes 同一套写法；K8s 的 Mi / Gi 就是 MiB / GiB）
var byteUnits = []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}

// BytesText 字节数 → 给人看的写法：按 1024 进位，最多两位小数（去掉末尾的 0），如 "1.5 KiB"、"16 MiB"
func BytesText(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	i := int(math.Floor(math.Log(float64(b)) / math.Log(1024)))
	i = min(i, len(byteUnits)-1)
	v := math.Round(float64(b)/math.Pow(1024, float64(i))*100) / 100
	return strconv.FormatFloat(v, 'f', -1, 64) + " " + byteUnits[i]
}

// MemoryUsageText 内存用量（K8s 数量写法，如 "262144Ki"）→ 给人看的写法；解析不了时原样
func MemoryUsageText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !quantityLike(raw) {
		return raw
	}
	return BytesText(model_v3.ParseMemory(raw))
}

// quantityLike 数字开头、去掉 K8s 的单位后缀后是数字
func quantityLike(raw string) bool {
	num := strings.TrimRight(raw, "KMGTPEikmgtpe")
	_, err := strconv.ParseFloat(num, 64)
	return err == nil
}

// CPUUsageText CPU 用量（"123456789n" 纳核或 "100m" 毫核）→ 毫核（"123m"）；1000m 以上写核数（"1.50"）；解析不了时原样
func CPUUsageText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var milli int64
	switch {
	case strings.HasSuffix(raw, "n"):
		nano, err := strconv.ParseInt(strings.TrimSuffix(raw, "n"), 10, 64)
		if err != nil {
			return raw
		}
		milli = nano / 1_000_000
	case strings.HasSuffix(raw, "m"):
		m, err := strconv.ParseInt(strings.TrimSuffix(raw, "m"), 10, 64)
		if err != nil {
			return raw
		}
		milli = m
	default:
		return raw
	}
	if milli >= 1000 {
		return fmt.Sprintf("%.2f", float64(milli)/1000)
	}
	return fmt.Sprintf("%dm", milli)
}
