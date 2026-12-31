package filemarks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/open-telemetry/opentelemetry-collector-contrib/extension/storage/filestorage"
	"github.com/open-telemetry/opentelemetry-collector-contrib/receiver/filelogreceiver"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/receiver/receivertest"

	"AtlHyper/atlhyper_agent/machineconfig"
)

func appendTo(t *testing.T, file, text string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func markOf(t *testing.T, file string) Mark {
	t.Helper()
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return Mark{Head: content[:min(len(content), machineconfig.FileHead)], Offset: int64(len(content))}
}

// read 真的起一个读文件的部件，读到有 enough 条、再等三遍（一条都不该多）为止，停下
func read(t *testing.T, state, include string, enough int) []string {
	t.Helper()
	ctx := context.Background()
	storage := filestorage.NewFactory()
	settings := storage.CreateDefaultConfig().(*filestorage.Config)
	settings.Directory = state
	store, err := storage.Create(ctx, extension.Settings{ID: component.NewID(storage.Type()), TelemetrySettings: componenttest.NewNopTelemetrySettings()}, settings)
	if err != nil {
		t.Fatal(err)
	}
	factory := filelogreceiver.NewFactory()
	config := factory.CreateDefaultConfig()
	if err := confmap.NewFromStringMap(map[string]any{"include": []any{include}, "start_at": "beginning", "fingerprint_size": machineconfig.FileHead, "storage": "file_storage", "poll_interval": "50ms"}).Unmarshal(config); err != nil {
		t.Fatal(err)
	}
	var id component.ID
	if err := id.UnmarshalText([]byte(machineconfig.ReceiverFiles)); err != nil {
		t.Fatal(err)
	}
	set, sink := receivertest.NewNopSettings(factory.Type()), new(consumertest.LogsSink)
	set.ID = id
	receiver, err := factory.CreateLogs(ctx, set, config, sink)
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.Start(ctx, storageOnly{component.NewID(storage.Type()): store}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); sink.LogRecordCount() < enough && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond)
	if err := receiver.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, logs := range sink.AllLogs() {
		for _, resource := range logs.ResourceLogs().All() {
			for _, scope := range resource.ScopeLogs().All() {
				for _, one := range scope.LogRecords().All() {
					lines = append(lines, one.Body().AsString())
				}
			}
		}
	}
	slices.Sort(lines)
	return lines
}

// 记的是采集器自己的格式：换了一版采集器、格式变了，这里先红。记过的从那里接着读，没有记的从头读，早就认得的照它自己记的；
// 去掉过又点名的，认得也从现在起
func TestAdd_TheReceiverUnderstands(t *testing.T) {
	logs, state := t.TempDir(), t.TempDir()
	old, named, rotated, again := filepath.Join(logs, "old.log"), filepath.Join(logs, "named.log"), filepath.Join(logs, "rotated.log"), filepath.Join(logs, "again.log")
	appendTo(t, old, "老的 1\n")
	appendTo(t, again, "去掉之前的\n")
	if got := read(t, state, logs+"/*.log", 2); !slices.Equal(got, []string{"去掉之前的", "老的 1"}) {
		t.Fatalf("第一次 %q", got)
	}
	appendTo(t, old, "老的 2\n") // 停着时写的：它认得这个文件，记成读过了也不算
	appendTo(t, named, strings.Repeat("点名之前的\n", 500))
	appendTo(t, rotated, "新来的 1\n")
	appendTo(t, again, "去掉之后的\n")
	dropped := markOf(t, again)
	dropped.Again = true
	if err := Add(t.Context(), state, machineconfig.ReceiverFiles, []Mark{markOf(t, old), markOf(t, named), dropped}); err != nil {
		t.Fatal(err)
	}
	appendTo(t, named, "点名之后的\n")
	appendTo(t, again, "又点名之后的\n")
	if got, want := read(t, state, logs+"/*.log", 4), []string{"又点名之后的", "新来的 1", "点名之后的", "老的 2"}; !slices.Equal(got, want) {
		t.Errorf("收到 %q，要 %q", got, want)
	}
}

// 以前什么都没有记过的也添得进去；读不懂的说出来，不把它冲掉
func TestAdd_Records(t *testing.T) {
	first, err := add(nil, []Mark{{Head: []byte("ab"), Offset: 2}})
	if err != nil || string(first) != "1\n"+`{"Fingerprint":{"first_bytes":"YWI="},"Offset":2}`+"\n" {
		t.Fatalf("%s %v", first, err)
	}
	kept := "1\n" + `{"Fingerprint":{"first_bytes":"YWI="},"Offset":7,"FileAttributes":{"x":"y"}}` + "\n"
	if got, err := add([]byte(kept), []Mark{{Head: []byte("abc"), Offset: 3}, {Head: []byte("b"), Offset: 1}}); err != nil || string(got) != "2"+kept[1:]+`{"Fingerprint":{"first_bytes":"Yg=="},"Offset":1}`+"\n" {
		t.Errorf("%s %v", got, err)
	}
	// 去掉过又点名的：换掉它自己的那一条，别的不动；一条只换一次，开头一样的第二个另外添
	other := `{"Fingerprint":{"first_bytes":"eg=="},"Offset":5}` + "\n"
	again := []Mark{{Head: []byte("abc"), Offset: 9, Again: true}, {Head: []byte("abd"), Offset: 8, Again: true}}
	if got, err := add([]byte("2"+kept[1:]+other), again); err != nil || string(got) != "3\n"+`{"Fingerprint":{"first_bytes":"YWJj"},"Offset":9}`+"\n"+other+`{"Fingerprint":{"first_bytes":"YWJk"},"Offset":8}`+"\n" {
		t.Errorf("%s %v", got, err)
	}
	for _, broken := range []string{"x", "2\n{}\n", "1\n[]\n"} {
		if got, err := add([]byte(broken), []Mark{{Head: []byte("a")}}); err == nil {
			t.Errorf("%q 读懂了：%s", broken, got)
		}
	}
}
