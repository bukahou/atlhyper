// Package logshape 整理外面的机器送来的一批日志：每一条按认得的几样重写，超过上限的不收。
//
// 送来的一切都不可信：资源上写的是谁一概不看（由采集器按主控认的写），属性只留知道的几样，内容太长的截掉、不是合法字符的换掉。
// ⛔ 内容不进我们自己的日志与报错。
package logshape

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	logs "go.opentelemetry.io/proto/otlp/logs/v1"
	"google.golang.org/protobuf/proto"

	"AtlHyper/model_v3/machine"
)

const (
	// maxUnpacked 一批解开之后最多多大：压缩包可以解出几千倍
	maxUnpacked = 16 << 20
	// maxText 一条的正文最长多少字节，maxWord 名字、路径最长多少
	maxText = 16 << 10
	maxWord = 256
	// maxAge、maxAhead 太早的、时钟快得离谱的不收
	maxAge   = 7 * 24 * time.Hour
	maxAhead = 10 * time.Minute
)

// ErrUnreadable 不是 OTLP 的日志，或大得离谱：再送也一样
var ErrUnreadable = errors.New("送来的日志读不懂")

// Batch 整理好的一批
type Batch struct {
	Records []Record
}

// Record 一条，Size 是它算在上限里的大小
type Record struct {
	At   time.Time
	Size int64
	log  *logs.LogRecord
}

// Read 解开并整理 body；认不出是什么的那几条不要
func Read(body []byte, encoding string, now time.Time) (Batch, error) {
	raw, err := unpack(body, encoding)
	if err != nil {
		return Batch{}, err
	}
	var req collogs.ExportLogsServiceRequest
	if proto.Unmarshal(raw, &req) != nil {
		return Batch{}, ErrUnreadable
	}
	var out Batch
	for _, resource := range req.ResourceLogs {
		for _, scope := range resource.ScopeLogs {
			for _, r := range scope.LogRecords {
				if record, ok := shape(r, now); ok {
					out.Records = append(out.Records, record)
				}
			}
		}
	}
	return out, nil
}

func unpack(body []byte, encoding string) ([]byte, error) {
	if encoding == "" {
		if len(body) > maxUnpacked {
			return nil, ErrUnreadable
		}
		return body, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, ErrUnreadable
	}
	defer zr.Close()
	raw, err := io.ReadAll(io.LimitReader(zr, maxUnpacked+1))
	if err != nil || len(raw) > maxUnpacked {
		return nil, ErrUnreadable
	}
	return raw, nil
}

// Encode 写回 OTLP；不压缩，只送给同一个 Pod 里的采集器
func (b Batch) Encode() ([]byte, error) {
	records := make([]*logs.LogRecord, len(b.Records))
	for i, r := range b.Records {
		records[i] = r.log
	}
	return proto.Marshal(&collogs.ExportLogsServiceRequest{ResourceLogs: []*logs.ResourceLogs{{ScopeLogs: []*logs.ScopeLogs{{LogRecords: records}}}}})
}

// 采集器给从文件里读来的写的属性
const (
	attrPath   = "log.file.path"
	attrStream = "log.iostream"
)

// containerFile Docker 放一个容器的日志的文件，编号在名字里
var containerFile = regexp.MustCompile(`/([0-9a-f]{64})-json\.log$`)

func shape(in *logs.LogRecord, now time.Time) (Record, bool) {
	at := time.Unix(0, int64(in.TimeUnixNano))
	if in.TimeUnixNano == 0 {
		at = time.Unix(0, int64(in.ObservedTimeUnixNano)) // 从文件里读来的不认里面写的时刻，用读到它的
	}
	if at.Before(now.Add(-maxAge)) || at.After(now.Add(maxAhead)) {
		return Record{}, false
	}
	out := &logs.LogRecord{TimeUnixNano: uint64(at.UnixNano()), ObservedTimeUnixNano: uint64(now.UnixNano())}
	text, attrs := "", map[string]string{}
	if fields := in.Body.GetKvlistValue(); fields != nil {
		text = journal(fields, attrs, out)
	} else {
		text = fromFile(in, attrs)
	}
	text = tidy(strings.TrimRight(text, "\r\n"), maxText)
	if text == "" || attrs[machine.AttrLogOrigin] == "" {
		return Record{}, false
	}
	out.Body = &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: text}}
	for _, key := range []string{machine.AttrLogSource, machine.AttrLogOrigin, machine.AttrLogIdentifier, machine.AttrLogStream} { // 次序固定：重送的写出来要一样
		if value := tidy(attrs[key], maxWord); value != "" {
			out.Attributes = append(out.Attributes, &common.KeyValue{Key: key, Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: value}}})
		}
	}
	return Record{At: at, Size: int64(proto.Size(out)), log: out}, true
}

// journal 系统日志的一条：正文在 MESSAGE 里，不是合法文字的是一串字节
func journal(fields *common.KeyValueList, attrs map[string]string, out *logs.LogRecord) string {
	get := func(key string) *common.AnyValue {
		for _, f := range fields.Values {
			if f.Key == key {
				return f.Value
			}
		}
		return nil
	}
	identifier := get("SYSLOG_IDENTIFIER").GetStringValue()
	unit := get("UNIT").GetStringValue() // systemd 说别的单元的事：写的是那个单元，不是 systemd 自己
	if unit == "" {
		unit = get("_SYSTEMD_UNIT").GetStringValue()
	}
	if unit == "" || unit == "init.scope" {
		unit = identifier
	}
	attrs[machine.AttrLogSource], attrs[machine.AttrLogOrigin], attrs[machine.AttrLogIdentifier] = machine.LogSourceJournal, unit, identifier
	if severity, ok := priorities[get("PRIORITY").GetStringValue()]; ok {
		out.SeverityNumber, out.SeverityText = severity.number, severity.text
	}
	message := get("MESSAGE")
	if list := message.GetArrayValue(); list != nil {
		raw := make([]byte, 0, len(list.Values))
		for _, v := range list.Values {
			raw = append(raw, byte(v.GetIntValue()+int64(v.GetDoubleValue())))
		}
		return string(raw)
	}
	return message.GetStringValue()
}

type severity struct {
	number logs.SeverityNumber
	text   string
}

// priorities syslog 的级别 → 入库的写法，与别处同一张对照表
var priorities = map[string]severity{
	"0": {logs.SeverityNumber_SEVERITY_NUMBER_FATAL, "FATAL"},
	"1": {logs.SeverityNumber_SEVERITY_NUMBER_ERROR, "ERROR"}, "2": {logs.SeverityNumber_SEVERITY_NUMBER_ERROR, "ERROR"}, "3": {logs.SeverityNumber_SEVERITY_NUMBER_ERROR, "ERROR"},
	"4": {logs.SeverityNumber_SEVERITY_NUMBER_WARN, "WARN"},
	"5": {logs.SeverityNumber_SEVERITY_NUMBER_INFO, "INFO"}, "6": {logs.SeverityNumber_SEVERITY_NUMBER_INFO, "INFO"},
	"7": {logs.SeverityNumber_SEVERITY_NUMBER_DEBUG, "DEBUG"},
}

// fromFile 从文件里读来的一行：Docker 放日志的那种文件是容器的，其余是点名的文件
func fromFile(in *logs.LogRecord, attrs map[string]string) string {
	path, stream := "", ""
	for _, a := range in.Attributes {
		switch a.Key {
		case attrPath:
			path = a.Value.GetStringValue()
		case attrStream:
			stream = a.Value.GetStringValue()
		}
	}
	if m := containerFile.FindStringSubmatch(path); m != nil {
		attrs[machine.AttrLogSource], attrs[machine.AttrLogOrigin] = machine.LogSourceContainer, m[1]
		if stream == "stdout" || stream == "stderr" {
			attrs[machine.AttrLogStream] = stream
		}
	} else {
		attrs[machine.AttrLogSource], attrs[machine.AttrLogOrigin] = machine.LogSourceFile, path
	}
	switch v := in.Body.GetValue().(type) {
	case *common.AnyValue_StringValue:
		return v.StringValue
	case *common.AnyValue_BytesValue:
		return string(v.BytesValue)
	case *common.AnyValue_IntValue:
		return strconv.FormatInt(v.IntValue, 10)
	}
	return ""
}

// tidy 合法的文字、最长 limit 字节，不从半个字中间断开
func tidy(s string, limit int) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}
