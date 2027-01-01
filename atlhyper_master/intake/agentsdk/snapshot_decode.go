package agentsdk

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	"AtlHyper/model_v3/cluster"
)

// decodeSnapshot 边收边解：最外层与遥测（otel）一层的列表逐个元素解，手里只留正在解的那一个元素的原文。
// 用 json.Decoder 一次解整份要先把整份原文攒进内存（缓冲按倍数涨，几十 MB 的快照要占两三倍），大集群上内存峰值大半是它。
// 解出来的与 json.Unmarshal 相同：键先按原样、再不分大小写地找，不认识的键跳过，同一个键出现两次以后面的为准
func decodeSnapshot(r io.Reader, out *cluster.ClusterSnapshot) error {
	_, err := decodeObject(json.NewDecoder(r), reflect.ValueOf(out).Elem())
	return err
}

var (
	snapshotFields  = jsonFieldsOf(reflect.TypeFor[cluster.ClusterSnapshot]())
	telemetryType   = reflect.TypeFor[cluster.OTelSnapshot]()
	telemetryFields = jsonFieldsOf(telemetryType)
)

// jsonFieldsOf 一个结构体的键 → 第几个字段（两处用到的结构体都没有内嵌字段）
func jsonFieldsOf(t reflect.Type) map[string]int {
	out := make(map[string]int, t.NumField())
	for i := range t.NumField() {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" && name != "-" {
			out[name] = i
		}
	}
	return out
}

func fieldNamed(fields map[string]int, key string) (int, bool) {
	if i, ok := fields[key]; ok {
		return i, true
	}
	for name, i := range fields {
		if strings.EqualFold(name, key) {
			return i, true
		}
	}
	return 0, false
}

// decodeObject 逐个键解进结构体 into；是 null 时什么都不写、present 为 false
func decodeObject(dec *json.Decoder, into reflect.Value) (present bool, err error) {
	if present, err = opening(dec, '{'); err != nil || !present {
		return present, err
	}
	fields := snapshotFields
	if into.Type() == telemetryType {
		fields = telemetryFields
	}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return true, err
		}
		key, _ := token.(string)
		if i, known := fieldNamed(fields, key); known {
			err = decodeField(dec, into.Field(i))
		} else {
			err = dec.Decode(new(json.RawMessage))
		}
		if err != nil {
			return true, fmt.Errorf("%s: %w", key, err)
		}
	}
	_, err = dec.Token() // 收尾的 }
	return true, err
}

func decodeField(dec *json.Decoder, field reflect.Value) error {
	switch {
	case field.Kind() == reflect.Slice:
		return decodeList(dec, field)
	case field.Kind() == reflect.Pointer && field.Type().Elem() == telemetryType:
		if field.IsNil() {
			field.Set(reflect.New(telemetryType))
		}
		present, err := decodeObject(dec, field.Elem())
		if !present {
			field.SetZero()
		}
		return err
	default:
		return dec.Decode(field.Addr().Interface())
	}
}

// decodeList 逐个元素解；null 是 nil，空列表是长度为 0 的切片（与 json.Unmarshal 相同）
func decodeList(dec *json.Decoder, field reflect.Value) error {
	present, err := opening(dec, '[')
	if err != nil || !present {
		field.SetZero()
		return err
	}
	list := reflect.MakeSlice(field.Type(), 0, 0)
	for dec.More() {
		if list.Len() == list.Cap() {
			grown := reflect.MakeSlice(field.Type(), list.Len(), max(16, list.Len()+list.Len()/2))
			reflect.Copy(grown, list)
			list = grown
		}
		list = list.Slice(0, list.Len()+1)
		if err := dec.Decode(list.Index(list.Len() - 1).Addr().Interface()); err != nil {
			return err
		}
	}
	field.Set(list)
	_, err = dec.Token() // 收尾的 ]
	return err
}

// opening 读一个对象或列表的开头；是 null 时 present 为 false，是别的就报错
func opening(dec *json.Decoder, want json.Delim) (present bool, err error) {
	token, err := dec.Token()
	switch {
	case err != nil:
		return false, err
	case token == nil:
		return false, nil
	case token != want:
		return false, fmt.Errorf("位置 %d 该是 %s，实际是 %v", dec.InputOffset(), want, token)
	}
	return true, nil
}
