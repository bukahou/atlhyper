package agentsdk

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/model/cluster"
	"AtlHyper/tools/bigcluster/agentside"
	"AtlHyper/tools/bigcluster/telemetry"
	"AtlHyper/tools/bigcluster/world"
)

// snapshotJSON 一份各类资源与遥测都有的快照的原文
func snapshotJSON(t testing.TB, nodes, podsPerNode, services int) []byte {
	t.Helper()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	w := world.New(world.Size{Nodes: nodes, PodsPerNode: podsPerNode}, now)
	snap := agentside.Snapshot(w, "c1", 1, now)
	snap.OTel = telemetry.Build(w, services, now)
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// 边收边解与一次解整份的结果一样
func TestDecodeSnapshot_SameAsUnmarshal(t *testing.T) {
	cases := map[string]string{
		"完整的一份":        string(snapshotJSON(t, 5, 20, 12)),
		"null":         `null`,
		"空对象":          `{}`,
		"列表为 null 与为空": `{"clusterId":"c1","pods":null,"nodes":[],"otel":null,"summary":{}}`,
		"不认识的键":        `{"clusterId":"c1","later":{"a":[1,2,{"b":null}]},"pods":[{"summary":{"name":"a","later":1}}]}`,
		"上一版多送的几样": `{"clusterId":"c1","namespaces":[{"summary":{"name":"shop"},"quotas":[{"name":"q"}],"limitRanges":[{"name":"l"}]}],` +
			`"deployments":[{"summary":{"name":"checkout"},"status":{"conditions":[{"type":"Progressing","status":"True","message":"m","lastUpdateTime":"2026-11-20T00:00:00Z","lastTransitionTime":"2026-11-20T00:00:00Z"}]}}],` +
			`"statefulSets":[{"summary":{"name":"db"},"spec":{"volumeClaimTemplates":[{"name":"data","storage":"20Gi","selector":{"a":"b"}}]}}],"jobs":[{"conditions":[{"type":"Complete","status":"True","lastUpdateTime":"x"}]}]}`,
		"键的大小写不同":  `{"ClusterID":"c1","PODS":[{"summary":{"name":"a"}}],"otel":{"APMServices":[{"name":"checkout"}]}}`,
		"后面还有别的内容": `{"clusterId":"c1"}` + "\n",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			var want, got cluster.ClusterSnapshot
			if err := json.Unmarshal([]byte(raw), &want); err != nil {
				t.Fatal(err)
			}
			if err := decodeSnapshot(strings.NewReader(raw), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("解出来的不一样")
			}
		})
	}
}

// 更新的 Station 多带一整段主控不认识的：其余的一样不少，当成没有带过
func TestDecodeSnapshot_LaterSectionChangesNothing(t *testing.T) {
	raw := string(snapshotJSON(t, 2, 5, 3))
	section := `"laterMiddleware":{"checkedAt":"2026-12-01T00:00:00Z","collecting":true,"systems":[{"id":"redis/shop/cache","instances":[{"pod":"cache-0","redis":{"primary":true}}]}]},`
	var want, got cluster.ClusterSnapshot
	if err := decodeSnapshot(strings.NewReader(raw), &want); err != nil {
		t.Fatal(err)
	}
	if err := decodeSnapshot(strings.NewReader("{"+section+raw[1:]), &got); err != nil {
		t.Fatal(err)
	}
	if len(want.Pods) != 10 || !reflect.DeepEqual(got, want) {
		t.Errorf("多带一段之后解出来的不一样（%d 个 Pod）", len(got.Pods))
	}
}

// 不完整的、类型不对的照样报错；读的一方给的错误（超过大小上限）原样传出来
func TestDecodeSnapshot_Errors(t *testing.T) {
	for name, raw := range map[string]string{
		"空":        ``,
		"列表没写完":    `{"clusterId":"c1","pods":[{"summary":{"name":"a"}}`,
		"对象没写完":    `{"clusterId":"c1"`,
		"不是对象":     `[1]`,
		"列表写成对象":   `{"pods":{}}`,
		"字段的类型不对":  `{"clusterId":7}`,
		"元素里的类型不对": `{"pods":[{"summary":{"name":7}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := decodeSnapshot(strings.NewReader(raw), new(cluster.ClusterSnapshot)); err == nil {
				t.Error("该报错")
			}
		})
	}
	raw := snapshotJSON(t, 2, 5, 3)
	for _, limit := range []int64{10, int64(len(raw) / 2), int64(len(raw) - 1)} {
		err := decodeSnapshot(&cappedReader{source: bytes.NewReader(raw), remaining: limit}, new(cluster.ClusterSnapshot))
		if !errors.Is(err, errSnapshotTooLarge) {
			t.Errorf("上限 %d 时的错误：%v", limit, err)
		}
	}
}

// 解一份快照要多少内存：不随原文的大小攒一份
func BenchmarkDecodeSnapshot(b *testing.B) {
	raw := snapshotJSON(b, 100, 30, 200)
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	for b.Loop() {
		if err := decodeSnapshot(io.Reader(bytes.NewReader(raw)), new(cluster.ClusterSnapshot)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecodeSnapshot_Whole(b *testing.B) {
	raw := snapshotJSON(b, 100, 30, 200)
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	for b.Loop() {
		if err := json.NewDecoder(bytes.NewReader(raw)).Decode(new(cluster.ClusterSnapshot)); err != nil {
			b.Fatal(err)
		}
	}
}

// 逐个字段解的两层结构体里，不能有这种解法认不出的字段：内嵌的、没写 json 名字的、字节切片（原文是字符串）、自己带解法的列表、带 string 选项的
func TestDecodeSnapshot_FieldsAreAllHandled(t *testing.T) {
	unmarshaler := reflect.TypeFor[json.Unmarshaler]()
	for _, typ := range []reflect.Type{reflect.TypeFor[cluster.ClusterSnapshot](), telemetryType} {
		if reflect.PointerTo(typ).Implements(unmarshaler) {
			t.Errorf("%s 自己带 UnmarshalJSON，逐个字段解会绕过它", typ)
		}
		for i := range typ.NumField() {
			f := typ.Field(i)
			name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
			switch {
			case f.Anonymous || (f.IsExported() && name == ""):
				t.Errorf("%s.%s 是内嵌的或没写 json 名字", typ, f.Name)
			case strings.Contains(options, "string"):
				t.Errorf("%s.%s 带 string 选项", typ, f.Name)
			case f.Type.Kind() == reflect.Slice && (f.Type.Elem().Kind() == reflect.Uint8 || reflect.PointerTo(f.Type).Implements(unmarshaler)):
				t.Errorf("%s.%s 是字节切片或自己带解法的列表", typ, f.Name)
			}
		}
	}
}
