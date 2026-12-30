package query

import (
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/machine"
)

const (
	olderID = "1111111111111111111111111111111111111111111111111111111111111111"
	newerID = "2222222222222222222222222222222222222222222222222222222222222222"
)

// 用户写的都经参数传，不拼进查询；只看这一台机器自己的表
func TestMachineLogsWhere(t *testing.T) {
	r := &machineLogRepository{}
	names := map[string]string{olderID: "shop-web", newerID: "shop-web", "3333": "shop-db"}
	hour := command.TimeWindow{Since: "1h"}
	for name, tc := range map[string]struct {
		params   command.QueryMachineLogsParams
		bySource bool
		has      []string
		hasNot   []string
		args     []any
	}{
		"只有时间": {command.QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour}, true,
			[]string{"WHERE ServiceName = ?", "INTERVAL 3600 SECOND"}, []string{"Body", "SeverityText", "LogAttributes"}, []any{"machine/backup-01"}},
		"关键词": {command.QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Query: "it's"}, true,
			[]string{"Body LIKE ?"}, []string{"it's"}, []any{"machine/backup-01", "%it's%"}},
		"同一个名字的容器有过两个编号": {command.QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Source: machine.LogSourceContainer, Origin: "shop-web"}, true,
			[]string{"LogAttributes['source'] = ?", "LogAttributes['origin'] IN (?, ?, ?)"}, nil, []any{"machine/backup-01", "container", olderID, newerID, "shop-web"}},
		"文件不按容器的名字认": {command.QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Source: machine.LogSourceFile, Origin: "shop-web"}, true,
			[]string{"LogAttributes['origin'] IN (?)"}, nil, []any{"machine/backup-01", "file", "shop-web"}},
		"数各来源的条数时不按来源筛": {command.QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Source: machine.LogSourceFile, Origin: "/var/log/a.log"}, false,
			[]string{"WHERE ServiceName = ?"}, []string{"LogAttributes"}, []any{"machine/backup-01"}},
	} {
		where, args, _, err := r.where(tc.params, names, tc.bySource)
		if err != nil {
			t.Errorf("%s：%v", name, err)
		}
		if !slices.Equal(args, tc.args) || strings.Count(where, "?") != len(args) {
			t.Errorf("%s：%s %v，要 %v", name, where, args, tc.args)
		}
		for _, part := range tc.has {
			if !strings.Contains(where, part) {
				t.Errorf("%s：%q 里没有 %q", name, where, part)
			}
		}
		for _, part := range tc.hasNot {
			if strings.Contains(where, part) {
				t.Errorf("%s：%q 里有 %q", name, where, part)
			}
		}
	}
	other, args, _, _ := r.where(command.QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Level: "other"}, nil, true)
	if !strings.Contains(other, "SeverityText NOT IN (") || strings.Count(other, "?") != len(args) {
		t.Errorf("%s %v", other, args)
	}
}

func TestOriginName(t *testing.T) {
	names := map[string]string{olderID: "shop-web"}
	for _, tc := range [][3]string{
		{machine.LogSourceContainer, olderID, "shop-web"},
		{machine.LogSourceContainer, newerID, "222222222222"}, // docker ps 的写法
		{machine.LogSourceContainer, "", ""},
		{machine.LogSourceFile, "/var/log/backup/today.log", "/var/log/backup/today.log"},
		{machine.LogSourceJournal, olderID, olderID},
	} {
		if got := originName(tc[0], tc[1], names); got != tc[2] {
			t.Errorf("%s %s：%q", tc[0], tc[1], got)
		}
	}
}

// 内存与重启次数在另一张表里；两张都先按服务名与指标名筛
func TestMachineContainersQuery_NarrowFirst(t *testing.T) {
	for _, q := range []string{runningContainersQuery, containerDirsQuery} {
		if strings.Contains(q, "%!") || strings.Count(q, "WHERE ServiceName = 'machine' AND MetricName IN ('") != 3 ||
			strings.Count(q, "FROM otel_metrics_sum") != 1 || strings.Count(q, "FROM otel_metrics_gauge") != 2 {
			t.Error(q)
		}
	}
}

// 在跑的不再列在停着的里；在跑的那一份太旧（Docker 答不上来、都停了）时不算在跑
func TestAddRunning(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	dirs := func() machine.Containers {
		return machine.Containers{Machine: "a", At: at, Stopped: []machine.StoppedContainer{{ID: olderID, ChangedAt: at}, {ID: newerID, ChangedAt: at}}}
	}
	web := []machine.Container{{ID: newerID, Name: "shop-web"}}
	now := dirs()
	addRunning(&now, machine.Containers{SeenAt: at.Add(-time.Minute), List: web})
	if len(now.List) != 1 || len(now.Stopped) != 1 || now.Stopped[0].ID != olderID || !now.At.Equal(at) {
		t.Errorf("%+v", now)
	}
	ahead := dirs()
	if addRunning(&ahead, machine.Containers{SeenAt: at.Add(30 * time.Second), List: web}); !ahead.At.Equal(at.Add(30 * time.Second)) {
		t.Errorf("在跑的看到得更晚：%v", ahead.At)
	}
	old := dirs()
	if addRunning(&old, machine.Containers{SeenAt: at.Add(-stillRunning - time.Second), List: web}); len(old.List) != 0 || len(old.Stopped) != 2 || !old.SeenAt.IsZero() {
		t.Errorf("%+v", old)
	}
}
