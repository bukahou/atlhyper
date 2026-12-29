package clickhouse

import "testing"

// 一条查询的上限跟着 ClickHouse 自己的走，再大也不超过 4 GiB；用到一半就改用磁盘
func TestMemoryLimit_Settings(t *testing.T) {
	for given, want := range map[int64]int64{0: 4 << 30, 768 << 20: 768 << 20, 64 << 30: 4 << 30} {
		got := (&memoryLimit{perQuery: given}).settings()
		if got["max_memory_usage"] != want || got["max_bytes_before_external_group_by"] != want/2 || got["max_bytes_before_external_sort"] != want/2 {
			t.Errorf("给了 %d：%v", given, got)
		}
	}
}
