package logshape

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	logs "go.opentelemetry.io/proto/otlp/logs/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"

	"AtlHyper/atlhyper_agent_v2/service/machineintake/otlpbody"
	"AtlHyper/model_v3/machine"
)

var now = time.Date(2027, 1, 2, 3, 4, 30, 0, time.UTC)

func text(s string) *common.AnyValue {
	return &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: s}}
}

func pairs(list ...string) []*common.KeyValue {
	var out []*common.KeyValue
	for i := 0; i < len(list); i += 2 {
		out = append(out, &common.KeyValue{Key: list[i], Value: text(list[i+1])})
	}
	return out
}

func journalRecord(at time.Time, fields ...string) *logs.LogRecord {
	return &logs.LogRecord{TimeUnixNano: uint64(at.UnixNano()), Body: &common.AnyValue{Value: &common.AnyValue_KvlistValue{KvlistValue: &common.KeyValueList{Values: pairs(fields...)}}}}
}

func fileRecord(body, path string, attrs ...string) *logs.LogRecord {
	return &logs.LogRecord{ObservedTimeUnixNano: uint64(now.UnixNano()), Body: text(body), Attributes: pairs(append([]string{"log.file.path", path}, attrs...)...)}
}

func packed(t *testing.T, zip bool, records ...*logs.LogRecord) []byte {
	t.Helper()
	raw, err := proto.Marshal(&collogs.ExportLogsServiceRequest{ResourceLogs: []*logs.ResourceLogs{{
		Resource:  &resource.Resource{Attributes: pairs("service.name", "checkout", "k8s.pod.name", "checkout-0", "host.name", "node-1")},
		ScopeLogs: []*logs.ScopeLogs{{Scope: &common.InstrumentationScope{Name: "forged"}, LogRecords: records}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if !zip {
		return raw
	}
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(raw)
	_ = w.Close()
	return out.Bytes()
}

// said 一条写成「级别 来源 哪一个 别的 | 正文」
func said(r Record) string {
	var attrs []string
	for _, a := range r.log.Attributes {
		attrs = append(attrs, a.Key+"="+a.Value.GetStringValue())
	}
	return strings.TrimSpace(r.log.SeverityText + " " + strings.Join(attrs, " ") + " | " + r.log.Body.GetStringValue())
}

const containerID = "3f2a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718"

// 三种来源各认各的；自称是谁的资源属性、别的属性一样都不留
func TestRead(t *testing.T) {
	at := now.Add(-time.Minute)
	bytesMessage := journalRecord(at, "SYSLOG_IDENTIFIER", "app", "_SYSTEMD_UNIT", "app.service")
	var list []*common.AnyValue
	for _, b := range []byte("caf\xc3\xa9 \xff") {
		list = append(list, &common.AnyValue{Value: &common.AnyValue_DoubleValue{DoubleValue: float64(b)}})
	}
	bytesMessage.Body.GetKvlistValue().Values = append(bytesMessage.Body.GetKvlistValue().Values, &common.KeyValue{Key: "MESSAGE", Value: &common.AnyValue{Value: &common.AnyValue_ArrayValue{ArrayValue: &common.ArrayValue{Values: list}}}})
	claiming := fileRecord("a line\n", "/var/log/backup/today.log", "service.name", "checkout", "k8s.pod.name", "checkout-0", "source", "journal", "origin", "sshd.service")
	claiming.TraceId, claiming.SeverityText = []byte("0123456789abcdef"), "FATAL"
	for _, zip := range []bool{false, true} {
		encoding := map[bool]string{true: "gzip"}[zip]
		got, err := Read(packed(t, zip,
			journalRecord(at, "MESSAGE", "cannot connect", "PRIORITY", "3", "SYSLOG_IDENTIFIER", "nightly-report", "_SYSTEMD_UNIT", "nightly-report.service", "_CMDLINE", "report --password x"),
			journalRecord(at, "MESSAGE", "Failed with result 'exit-code'.", "PRIORITY", "4", "SYSLOG_IDENTIFIER", "systemd", "_SYSTEMD_UNIT", "init.scope", "UNIT", "nightly-report.service"),
			journalRecord(at, "MESSAGE", "link is down", "PRIORITY", "6", "SYSLOG_IDENTIFIER", "kernel"),
			bytesMessage,
			fileRecord("ready\n", "/var/lib/docker/containers/"+containerID+"/"+containerID+"-json.log", "log.iostream", "stderr"),
			claiming,
			journalRecord(at, "PRIORITY", "3", "_SYSTEMD_UNIT", "quiet.service"), fileRecord("\r\n", "/var/log/a.log"), fileRecord("no path", ""),
		), encoding, now)
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, r := range got.Records {
			lines = append(lines, said(r))
		}
		want := []string{
			"ERROR source=journal origin=nightly-report.service identifier=nightly-report | cannot connect",
			"WARN source=journal origin=nightly-report.service identifier=systemd | Failed with result 'exit-code'.",
			"INFO source=journal origin=kernel identifier=kernel | link is down",
			"source=journal origin=app.service identifier=app | café \uFFFD",
			"source=container origin=" + containerID + " stream=stderr | ready",
			"source=file origin=/var/log/backup/today.log | a line",
		}
		if !slices.Equal(lines, want) {
			t.Errorf("压缩 = %v：\n%s\n要\n%s", zip, strings.Join(lines, "\n"), strings.Join(want, "\n"))
		}
		raw, err := got.Encode()
		if err != nil {
			t.Fatal(err)
		}
		for _, forged := range []string{"checkout", "node-1", "forged", "password", "FATAL", "0123456789abcdef"} {
			if bytes.Contains(raw, []byte(forged)) {
				t.Errorf("交出去的里面还有 %s", forged)
			}
		}
	}
}

// 太早的、时钟快得离谱的不收；太长的截掉，不从半个字中间断
func TestRead_Bounds(t *testing.T) {
	long := strings.Repeat("字", 10000)
	got, err := Read(packed(t, false,
		journalRecord(now.Add(-8*24*time.Hour), "MESSAGE", "old", "SYSLOG_IDENTIFIER", "a"), journalRecord(now.Add(time.Hour), "MESSAGE", "ahead", "SYSLOG_IDENTIFIER", "a"),
		journalRecord(now.Add(5*time.Minute), "MESSAGE", long, "SYSLOG_IDENTIFIER", strings.Repeat("b", 1000)),
	), "", now)
	if err != nil || len(got.Records) != 1 {
		t.Fatalf("%d 条 %v", len(got.Records), err)
	}
	r := got.Records[0].log
	if body := r.Body.GetStringValue(); len(body) > maxText || len(body) < maxText-3 || !strings.HasPrefix(long, body) || !utf8.ValidString(body) {
		t.Errorf("正文截成 %d 字节", len(body))
	}
	if name := r.Attributes[1].Value.GetStringValue(); len(name) != maxWord {
		t.Errorf("名字截成 %d 字节", len(name))
	}
	for name, body := range map[string][]byte{"不是 OTLP": []byte("hello"), "解出来大得离谱": bomb(t)} {
		encoding := ""
		if name != "不是 OTLP" {
			encoding = "gzip"
		}
		if _, err := Read(body, encoding, now); !errors.Is(err, otlpbody.ErrUnreadable) {
			t.Errorf("%s：%v", name, err)
		}
	}
	if _, err := Read([]byte("not gzip"), "gzip", now); !errors.Is(err, otlpbody.ErrUnreadable) {
		t.Errorf("不是压缩包：%v", err)
	}
}

// bomb 写得都对，只是解开之后太大
func bomb(t *testing.T) []byte {
	t.Helper()
	records := make([]*logs.LogRecord, otlpbody.MaxUnpacked>>20+1)
	for i := range records {
		records[i] = fileRecord(strings.Repeat("x", 1<<20), "/var/log/a.log")
	}
	return packed(t, true, records...)
}

// 容器的输出只有两种，别的写法不要
func TestRead_Stream(t *testing.T) {
	path := "/var/lib/docker/containers/x/" + strings.Repeat("a", 64) + "-json.log"
	for stream, want := range map[string]string{"stdout": "stdout", "stderr": "stderr", "<b>": ""} {
		got, err := Read(packed(t, false, fileRecord("hi", path, "log.iostream", stream)), "", now)
		if err != nil || len(got.Records) != 1 {
			t.Fatal(got, err)
		}
		given := ""
		for _, a := range got.Records[0].log.Attributes {
			if a.Key == machine.AttrLogStream {
				given = a.Value.GetStringValue()
			}
		}
		if given != want {
			t.Errorf("%q 写成 %q", stream, given)
		}
	}
}

// lines n 条，时刻都是 at，每条约 1 KB
func lines(at time.Time, n int) Batch {
	var b Batch
	for i := range n {
		r, ok := shape(journalRecord(at, "MESSAGE", fmt.Sprintf("%06d ", i)+strings.Repeat("x", 1000), "SYSLOG_IDENTIFIER", "app"), at)
		if !ok {
			panic("造的不对")
		}
		b.Records = append(b.Records, r)
	}
	return b
}

// 每台每分钟约 1 MB，按日志自己的时刻算；超过的丢掉，数得出丢了多少；别的机器不受影响；没有交成的退回去，不算两遍
func TestLimits(t *testing.T) {
	l := NewLimits()
	admit := func(id string, b Batch) (int, func()) {
		t.Helper()
		undo, later := l.Admit(id, id, &b, now)
		if later {
			t.Fatalf("%s 说晚点再送", id)
		}
		return len(b.Records), undo
	}
	fits, undo := admit("a", lines(now, 2000))
	if fits < 900 || fits > 1048 {
		t.Fatalf("一分钟收了 %d 条约 1 KB 的", fits)
	}
	drops := l.Drops(now)
	if len(drops) != 1 || drops[0].Machine != "a" || drops[0].Lines != int64(2000-fits) || drops[0].Bytes < 900_000 || !drops[0].LastAt.Equal(now) {
		t.Errorf("没收的：%+v", drops)
	}
	undo()
	undo() // 退一次就够
	if again, _ := admit("a", lines(now, 2000)); again != fits || l.Drops(now)[0].Lines != int64(2000-fits) {
		t.Errorf("没有交成、再送来一遍：收 %d 条，说没收 %d 条", again, l.Drops(now)[0].Lines)
	}
	if n, _ := admit("a", lines(now, 1)); n != 0 {
		t.Error("这一分钟满了还收")
	}
	if n, _ := admit("a", lines(now.Add(-time.Hour), 500)); n != 500 {
		t.Errorf("断开时候的补传算在它自己那一分钟里：收了 %d 条", n)
	}
	if n, _ := admit("b", lines(now, 500)); n != 500 {
		t.Errorf("别的机器：收了 %d 条", n)
	}
	if drops := l.Drops(now.Add(2 * time.Hour)); len(drops) != 0 {
		t.Errorf("两小时前的不再说：%+v", drops)
	}
}

// 补传一下子来一堆：一分钟最多到这么多，再多的整批晚点再送，过一分钟又收
func TestLimits_Pace(t *testing.T) {
	l := NewLimits()
	accepted := 0
	for i := range 40 { // 每批约 0.5 MB，各在不同的分钟里
		b := lines(now.Add(-time.Duration(i+1)*time.Hour), 500)
		if _, later := l.Admit("a", "a", &b, now); later {
			break
		}
		accepted++
	}
	if accepted < 14 || accepted > 17 {
		t.Errorf("一分钟里收了 %d 批约半兆的", accepted)
	}
	b := lines(now, 500)
	if _, later := l.Admit("a", "a", &b, now.Add(time.Minute)); later {
		t.Error("过了一分钟还不收")
	}
	if len(l.Drops(now)) != 0 {
		t.Error("晚点再送的不算丢")
	}
	huge := lines(now, 10000) // 比一分钟的还大的一批，不能永远收不下
	if _, later := NewLimits().Admit("b", "b", &huge, now); later {
		t.Error("一批就超过上限的，一直说晚点再送")
	}
}

// 名字只是像的不当成容器的：编号要是 64 位的十六进制
func TestRead_NotAContainer(t *testing.T) {
	path := "/var/log/app-json.log"
	got, err := Read(packed(t, false, fileRecord("hi", path)), "", now)
	if err != nil || len(got.Records) != 1 {
		t.Fatal(got, err)
	}
	if attrs := got.Records[0].log.Attributes; attrs[0].Value.GetStringValue() != machine.LogSourceFile || attrs[1].Value.GetStringValue() != path {
		t.Errorf("%v", attrs)
	}
}
