// Package filemarks 替采集器读文件的部件（file_log）记一笔：这几个文件，前面这些算读过了。
//
// 它自己分不出「刚点名的」与「轮转出来的」：以前读过任何一个文件的话，新认识的都从头读。所以配置里一律写从头读，
// 刚点名的那几个原来就有的内容，趁它停着的时候添进它记「读到哪了」的地方。它按开头那一段内容认文件，不看路径，
// 这里也一样：已经认得的（换了一条写法来点名的、停了又起来的）不动，照它自己记的接着读；去掉过又点名的才改。
package filemarks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/open-telemetry/opentelemetry-collector-contrib/extension/storage/filestorage"
	"github.com/open-telemetry/opentelemetry-collector-contrib/pkg/stanza/adapter"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension"
	"go.uber.org/zap"
)

// Mark 一个文件：开头的一段内容（最多 machineconfig.FileHead 个字节），与读到了第几个字节
type Mark struct {
	Head   []byte
	Offset int64
	Again  bool // 去掉过又点名的：已经认得的也改到 Offset
}

// knownFiles 部件把认得的文件记在哪一项里
const knownFiles = "file_input.knownFiles"

// record 它记的一个文件里，这里用得到的两项
type record struct {
	Fingerprint struct {
		FirstBytes []byte `json:"first_bytes"`
	}
	Offset int64
}

// storageOnly 部件只向它要存东西的地方
type storageOnly map[component.ID]component.Component

func (s storageOnly) GetExtensions() map[component.ID]component.Component { return s }

// Add 往 dir 里 receiver 这个部件记着的后面添上几个；它要停着
func Add(ctx context.Context, dir, receiver string, marks []Mark) (err error) {
	if len(marks) == 0 {
		return nil
	}
	var id component.ID
	if err := id.UnmarshalText([]byte(receiver)); err != nil {
		return err
	}
	factory := filestorage.NewFactory()
	settings := factory.CreateDefaultConfig().(*filestorage.Config)
	settings.Directory, settings.Recreate = dir, true // 写坏了时换一份新的，与配置里一样
	storage := component.NewID(factory.Type())
	store, err := factory.Create(ctx, extension.Settings{ID: storage, TelemetrySettings: component.TelemetrySettings{Logger: zap.NewNop()}}, settings)
	if err != nil {
		return fmt.Errorf("打开 %s：%w", dir, err)
	}
	client, err := adapter.GetStorageClient(ctx, storageOnly{storage: store}, &storage, id)
	if err != nil {
		return fmt.Errorf("打开 %s 里 %s 的：%w", dir, receiver, err)
	}
	defer func() { err = errors.Join(err, client.Close(ctx)) }()
	before, err := client.Get(ctx, knownFiles)
	if err != nil {
		return err
	}
	after, err := add(before, marks)
	if err != nil {
		return err
	}
	return client.Set(ctx, knownFiles, after)
}

// add 记着的是一串 JSON：先是个数，后面一个文件一条。原来的几条原样留着
func add(known []byte, marks []Mark) ([]byte, error) {
	var records []json.RawMessage
	var heads [][]byte
	if known != nil {
		in, count := json.NewDecoder(bytes.NewReader(known)), 0
		if err := in.Decode(&count); err != nil {
			return nil, fmt.Errorf("读到哪了的记录读不懂：%w", err)
		}
		for range count {
			var raw json.RawMessage
			var one record
			if err := in.Decode(&raw); err != nil {
				return nil, fmt.Errorf("读到哪了的记录读不懂：%w", err)
			}
			if err := json.Unmarshal(raw, &one); err != nil {
				return nil, fmt.Errorf("读到哪了的记录读不懂：%w", err)
			}
			records, heads = append(records, raw), append(heads, one.Fingerprint.FirstBytes)
		}
	}
	for _, mark := range marks {
		at := slices.IndexFunc(heads, func(head []byte) bool { return len(head) > 0 && bytes.HasPrefix(mark.Head, head) }) // 它也是从头找、用第一个对得上的
		if at >= 0 && !mark.Again {
			continue
		}
		one := record{Offset: mark.Offset}
		one.Fingerprint.FirstBytes = mark.Head
		raw, err := json.Marshal(one)
		if err != nil {
			return nil, err
		}
		if at >= 0 {
			records[at], heads[at] = raw, mark.Head
			continue
		}
		records = append(records, raw)
	}
	var out bytes.Buffer
	to := json.NewEncoder(&out)
	err := to.Encode(len(records))
	for _, raw := range records {
		err = errors.Join(err, to.Encode(raw))
	}
	return out.Bytes(), err
}
