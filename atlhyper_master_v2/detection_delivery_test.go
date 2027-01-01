package atlhyper_master_v2

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/probes"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// 快照送到主控的路上不总是好的：集群的时钟与主控差几分钟、快照迟到、内存读数时有时无

// twinWorlds 两个集群的探测与按小时的统计，按集群分给各自的
type twinWorlds struct{ east, west *sceneWorld }

func (t twinWorlds) of(clusterID string) *sceneWorld {
	if clusterID == "west" {
		return t.west
	}
	return t.east
}

func (t twinWorlds) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, wait time.Duration) (*command.Result, error) {
	return t.of(req.ClusterID).ExecuteCommandSync(ctx, req, wait)
}

func (t twinWorlds) ServicesHour(ctx context.Context, clusterID string, hour time.Time) (*cluster.ServicesHour, error) {
	return t.of(clusterID).ServicesHour(ctx, clusterID, hour)
}

func (t twinWorlds) OperationsHour(ctx context.Context, clusterID string, hour time.Time) ([]apm.HourOperation, bool, error) {
	return t.of(clusterID).OperationsHour(ctx, clusterID, hour)
}

// probedBy 主控从哪儿查：只有一个集群时就是它自己
func (w *sceneWorld) probedBy() probes.CommandRunner {
	if w.twin != nil {
		return twinWorlds{w, w.twin}
	}
	return w
}

// sceneRoad 快照从集群到主控的路
type sceneRoad struct {
	// skew 集群的时钟比主控快多少（负 = 慢）：快照里的时刻全部差这么多
	skew time.Duration
	// late 此刻送到的快照是多久以前拼的；noMemory 此刻 metrics-server 没有读数
	late     func(now time.Time) time.Duration
	noMemory func(now time.Time) bool

	waiting []*cluster.ClusterSnapshot
	made    []time.Time
	arrived time.Time // 送到过的最新一份是什么时候拼的
}

// send 拼好的快照上路；这一刻送到的写回 snap，没有新的送到时返回 false
func (r *sceneRoad) send(snap *cluster.ClusterSnapshot, now time.Time) bool {
	if r == nil {
		return true
	}
	if r.noMemory != nil && r.noMemory(now) {
		for i := range snap.Pods {
			snap.Pods[i].Status.MemoryUsage = ""
		}
	}
	if r.skew == 0 && r.late == nil {
		return true
	}
	own := overTheWire(snap)
	if r.skew != 0 {
		shiftTimes(reflect.ValueOf(own).Elem(), r.skew)
	}
	r.waiting, r.made = append(r.waiting, own), append(r.made, now)
	by, found := now, -1
	if r.late != nil {
		by = now.Add(-r.late(now))
	}
	for i, at := range r.made {
		if !at.After(by) && at.After(r.arrived) {
			found = i
		}
	}
	if found < 0 {
		return false
	}
	*snap, r.arrived = *r.waiting[found], r.made[found]
	r.waiting, r.made = r.waiting[found+1:], r.made[found+1:]
	return true
}

// overTheWire 编码再解码：与原来的不共用任何东西
func overTheWire(snap *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
	raw, err := json.Marshal(snap)
	if err != nil {
		panic(err)
	}
	out := &cluster.ClusterSnapshot{}
	if err := json.Unmarshal(raw, out); err != nil {
		panic(err)
	}
	return out
}

var timeType = reflect.TypeFor[time.Time]()

// shiftTimes 里面写的时刻全部挪 by：时间值、RFC 3339 的字符串、Unix 纳秒
func shiftTimes(v reflect.Value, by time.Duration) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() && v.Kind() == reflect.Pointer {
			shiftTimes(v.Elem(), by)
		}
	case reflect.Slice:
		for i := range v.Len() {
			shiftTimes(v.Index(i), by)
		}
	case reflect.String:
		if text := v.String(); len(text) >= 20 && text[4] == '-' && text[10] == 'T' && v.CanSet() {
			if at, err := time.Parse(time.RFC3339, text); err == nil {
				v.SetString(at.Add(by).Format(time.RFC3339))
			}
		}
	case reflect.Struct:
		if v.Type() == timeType {
			if at := v.Interface().(time.Time); !at.IsZero() && v.CanSet() {
				v.Set(reflect.ValueOf(at.Add(by)))
			}
			return
		}
		if minute, ok := v.Addr().Interface().(*apm.MinuteStats); ok {
			minute.Start += int64(by.Seconds())
			return
		}
		if minute, ok := v.Addr().Interface().(*logmodel.MinuteCount); ok {
			minute.Start += int64(by.Seconds())
			return
		}
		for i := range v.NumField() {
			f, name := v.Field(i), v.Type().Field(i).Name
			if f.Kind() == reflect.Int64 && strings.HasSuffix(name, "UnixNano") && f.Int() != 0 && f.CanSet() {
				f.SetInt(f.Int() + int64(by))
				continue
			}
			shiftTimes(f, by)
		}
	}
}
