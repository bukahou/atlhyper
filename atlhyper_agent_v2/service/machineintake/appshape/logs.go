package appshape

import (
	"time"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	logs "go.opentelemetry.io/proto/otlp/logs/v1"
	"google.golang.org/protobuf/proto"

	"AtlHyper/atlhyper_agent_v2/service/machineintake/otlpbody"
	"AtlHyper/atlhyper_agent_v2/service/machineintake/quota"
)

// maxSeverity 级别最长多少字节
const maxSeverity = 16

// Logs 整理应用自己送来的日志；一条是一份
func Logs(body []byte, encoding string, from Sender, now time.Time) (Batch, error) {
	var req collogs.ExportLogsServiceRequest
	if err := otlpbody.Decode(body, encoding, &req); err != nil {
		return Batch{}, err
	}
	type group struct {
		rest    *logs.ResourceLogs
		records []*logs.LogRecord
		first   int // 第一条是第几份
	}
	var groups []group
	var items []quota.Item
	for _, rl := range req.ResourceLogs {
		who := identify(rl.Resource, from)
		for _, sl := range rl.ScopeLogs {
			g := group{first: len(items), rest: &logs.ResourceLogs{Resource: who.resource, ScopeLogs: []*logs.ScopeLogs{{Scope: tidyScope(sl.Scope)}}}}
			for _, r := range sl.LogRecords {
				if record, at, ok := tidyRecord(r, now); ok {
					g.records = append(g.records, record)
					items = append(items, quota.Item{At: at, Size: int64(proto.Size(record)), Count: 1, Refused: who.refused})
				}
			}
			groups = append(groups, g)
		}
	}
	return Batch{items: items, encode: func(keep []bool) proto.Message {
		out := &collogs.ExportLogsServiceRequest{}
		for _, g := range groups {
			var records []*logs.LogRecord
			for i, r := range g.records {
				if keep[g.first+i] {
					records = append(records, r)
				}
			}
			if len(records) > 0 {
				g.rest.ScopeLogs[0].LogRecords = records
				out.ResourceLogs = append(out.ResourceLogs, g.rest)
			}
		}
		return out
	}}, nil
}

func tidyRecord(in *logs.LogRecord, now time.Time) (*logs.LogRecord, time.Time, bool) {
	nanos := in.GetTimeUnixNano()
	if nanos == 0 {
		nanos = in.GetObservedTimeUnixNano()
	}
	at, ok := moment(nanos, now)
	body, whole := tidyValue(in.GetBody(), maxValue)
	if !ok || !whole {
		return nil, at, false
	}
	out := &logs.LogRecord{
		TimeUnixNano: uint64(at.UnixNano()), ObservedTimeUnixNano: uint64(now.UnixNano()), SeverityText: otlpbody.Tidy(in.SeverityText, maxSeverity), Body: body,
		Attributes: tidyAttributes(in.Attributes, maxAttributes, maxValue), TraceId: idOf(in.TraceId, traceIDLength), SpanId: idOf(in.SpanId, spanIDLength), Flags: in.Flags,
	}
	if body.GetStringValue() == "" && body.GetKvlistValue() == nil && len(out.Attributes) == 0 {
		return nil, at, false
	}
	if _, known := logs.SeverityNumber_name[int32(in.SeverityNumber)]; known {
		out.SeverityNumber = in.SeverityNumber
	}
	return out, at, true
}
