package query

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// dev 与 prod 共用 ClickHouse：容量的三条查询都必须带时间窗与 LIMIT，指标名只用统一名清单里的
func TestCapacityQueries_BoundedAndCatalogued(t *testing.T) {
	queries := map[string]string{
		"节点内存":      nodeMemoryDailyQuery(),
		"节点磁盘":      diskDailyQuery(),
		"PVC":       volumeDailyQuery(),
		"容器用量":      containerUsageQuery(),
		"PVC 现在":    volumeNowQuery(),
		"PVC 曲线":    volumeSeriesQuery(false),
		"一个 PVC 曲线": volumeSeriesQuery(true),
	}
	for name, q := range queries {
		if !strings.Contains(q, "TimeUnix >= now() - INTERVAL ? SECOND") {
			t.Errorf("%s 查询缺时间窗:\n%s", name, q)
		}
		if !strings.Contains(q, "LIMIT ") {
			t.Errorf("%s 查询缺 LIMIT:\n%s", name, q)
		}
	}
	for _, m := range []string{KubeletVolumeAvailable, KubeletVolumeCapacity} {
		if !strings.Contains(queries["PVC"], "'"+m+"'") {
			t.Errorf("PVC 查询没用 %s", m)
		}
	}
	for _, m := range []string{KubeletContainerCPU, KubeletContainerMemory} {
		if !strings.Contains(queries["容器用量"], "'"+m+"'") {
			t.Errorf("容器用量查询没用 %s", m)
		}
	}
	if !strings.Contains(queries["PVC"], "['"+kubeletAttrPVC+"'] != ''") {
		t.Error("PVC 查询要排除不是 PVC 的卷")
	}
	disk := queries["节点磁盘"]
	for _, m := range []string{"node_filesystem_size_bytes", "node_filesystem_avail_bytes"} {
		if !strings.Contains(disk, "'"+m+"'") || !slices.Contains(NodeExporterMetrics, m) {
			t.Errorf("节点磁盘查询要用统一名清单里的 %s", m)
		}
	}
	if !strings.Contains(disk, "Attributes['fstype'] NOT IN ('tmpfs', 'devtmpfs', 'overlay', 'squashfs')") || !strings.Contains(disk, "Attributes['mountpoint'] != ''") {
		t.Error("节点磁盘只看已挂载的真实文件系统（与节点详情的分区同一个过滤）")
	}
	q := kubeletStatsCollectedQuery()
	for _, m := range KubeletStatsMetrics {
		if !strings.Contains(q, "'"+m+"'") {
			t.Errorf("自检漏了 %s", m)
		}
	}
}

func TestNodeNameOfHost(t *testing.T) {
	ips := map[string]string{"192.0.2.10": "worker-1"}
	if nodeNameOfHost("192.0.2.10", ips) != "worker-1" || nodeNameOfHost("worker-2", ips) != "worker-2" || nodeNameOfHost("worker-3", nil) != "worker-3" {
		t.Error("标识是 IP 时换成节点名，否则原样")
	}
}

// 套了子查询的：外层的别名不能与子查询的列同名（同名时 ClickHouse 先用同层别名，max(capacity - avail) 成了聚合套聚合，错误 184）
func TestCapacityQueries_OuterAliasesDoNotShadow(t *testing.T) {
	alias := regexp.MustCompile(`AS (\w+)`)
	for name, q := range map[string]string{
		"节点内存": nodeMemoryDailyQuery(), "节点磁盘": diskDailyQuery(), "PVC": volumeDailyQuery(), "PVC 现在": volumeNowQuery(),
		"PVC 曲线": volumeSeriesQuery(false),
	} {
		cut := strings.Index(q, "FROM (")
		if cut < 0 {
			t.Fatalf("%s 没有子查询", name)
		}
		inner := map[string]bool{}
		for _, m := range alias.FindAllStringSubmatch(q[cut:], -1) {
			inner[m[1]] = true
		}
		for _, m := range alias.FindAllStringSubmatch(q[:cut], -1) {
			if inner[m[1]] {
				t.Errorf("%s 的外层别名 %s 与子查询的列同名", name, m[1])
			}
		}
	}
}

// 每天的最大值三份：节点内存、PVC、节点各分区；分区按节点名交回（主机标识是 IP 时换成名字），挑哪一块不在这里定
func TestCapacityDaily_Disks(t *testing.T) {
	db := sqliteDB(t)
	client := &cannedClient{db: db, canned: map[string]string{
		nodeMemoryDailyQuery(): `SELECT 'node-a' AS host, '2026-12-04' AS day, 40.5 AS max_used, 8589934592.0 AS max_total`,
		volumeDailyQuery():     `SELECT 'ns' AS ns, 'pvc' AS pvc, '2026-12-04' AS day, 10.0 AS max_used, 100.0 AS max_capacity WHERE 0`,
		diskDailyQuery(): `SELECT '192.0.2.10' AS host, '/' AS mp, '/dev/mapper/vg-root' AS dev, 'ext4' AS fs, '2026-12-04' AS day, 25.15 AS max_used, 487900000000.0 AS max_total
			UNION ALL SELECT '192.0.2.10', '/boot', '/dev/sda2', 'ext4', '2026-12-04', 16.0, 1900000000.0`,
	}}
	r := &capacityRepository{client: client, ips: &metricsRepository{client: client, ipMap: map[string]string{"192.0.2.10": "node-a"}, ipMapTime: time.Now(), ipMapTTL: time.Hour}}
	got, err := r.CapacityDaily(context.Background(), 8*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Disks) != 2 || got.Disks[0].Node != "node-a" || got.Disks[0].Mount != "/" || got.Disks[0].Device != "/dev/mapper/vg-root" ||
		got.Disks[0].FSType != "ext4" || got.Disks[0].Day != "2026-12-04" || got.Disks[0].MaxPct != 25.15 || got.Disks[0].TotalBytes != 487900000000 ||
		got.Disks[1].Mount != "/boot" {
		t.Errorf("各分区每天的最大值：%+v", got.Disks)
	}
	if len(got.Nodes) != 1 || got.Truncated {
		t.Errorf("节点内存照旧、没截断：%+v", got)
	}
	if args := client.args[diskDailyQuery()]; len(args) != 1 || args[0] != int64(8*24*3600) {
		t.Errorf("节点磁盘查询带时间窗：%v", args)
	}
}
