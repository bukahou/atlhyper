package sustained

import (
	"context"
	"maps"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
)

const (
	// operationHoursPerRound 一份快照最多从库里读几个小时的接口统计：在处理快照的路上，接口多的集群一个小时要读十几毫秒，
	// 平时那二十来个小时分几份快照读完
	operationHoursPerRound = 6
	// operationHoursKept 读过的留多久没人用就丢：平时没有过线的服务，一份都不留
	operationHoursKept = 20 * time.Minute
)

// operationHour 一个整点小时：服务键 → 各接口
type operationHour struct {
	services map[string][]apm.HourOperation
	used     time.Time
}

// operationHours 读过的各接口按小时的统计
type operationHours struct {
	reader aiops.OperationHourReader // nil = 没有这份统计
	hours  map[int64]*operationHour
	left   int // 这一份快照还能读几个小时
	// ownLeft 各接口和自己平时比（slow_operation.go）的那一份：分开算，别让它用完了上面的，过了线的服务那边就要多等一份快照
	ownLeft int
}

func newOperationHours(reader aiops.ServiceHourReader) operationHours {
	r, _ := reader.(aiops.OperationHourReader)
	return operationHours{reader: r, hours: map[int64]*operationHour{}}
}

// operationsAt 一个整点小时里这个服务的各接口；left 是还能读几个小时（left、ownLeft 中的一个）。
// known 为假 = 这个小时没有存着；waiting = 这一份快照的读数用完了，下一份再问
func (s *hourStore) operationsAt(hour time.Time, key string, now time.Time, left *int) (rows []apm.HourOperation, known, waiting bool) {
	o := &s.operations
	if o.reader == nil {
		return nil, false, false
	}
	one := o.hours[hour.Unix()]
	if one == nil {
		if *left == 0 {
			return nil, false, true
		}
		*left--
		one = &operationHour{used: now}
		o.hours[hour.Unix()] = one
		ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
		defer cancel()
		stored, ok, err := o.reader.OperationsHour(ctx, s.clusterID, hour)
		if err != nil {
			log.Warn("读各接口按小时的统计失败，过一会儿再读", "cluster", s.clusterID, "hour", hour, "err", err)
		}
		if !ok && err == nil {
			*left++ // 没存着的不用读库，不占份额
		}
		if ok && err == nil {
			one.services = map[string][]apm.HourOperation{}
			for _, row := range stored {
				service := aiops.ServiceKey(row.Namespace, row.Service, row.Environment)
				one.services[service] = append(one.services[service], row)
			}
		}
	}
	if one.services == nil { // 刚过去的那个小时要过十来分钟才备好：readAgain 之后再问，不当它一直没有
		return nil, false, false
	}
	one.used = now
	return one.services[key], true, false
}

// nextRound 新的一份快照：又能读几个小时，一阵没人用的丢掉
func (o *operationHours) nextRound(now time.Time) {
	o.left, o.ownLeft = operationHoursPerRound, operationHoursPerRound
	maps.DeleteFunc(o.hours, func(_ int64, h *operationHour) bool {
		return now.Sub(h.used) > operationHoursKept || h.services == nil && now.Sub(h.used) >= readAgain
	})
}
